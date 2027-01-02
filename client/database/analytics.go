package database

import (
	"context"
	"fmt"
	"time"

	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

// The first observation owns the dimensions and timestamp. Retries and
// out-of-order final snapshots can only increase the recorded progress.
func (c *Client) prepareRecordMeasurementStmt() error {
	stmt, err := c.DB.Prepare(`
        INSERT INTO measurements AS a (
            view_id, visit_id, entry, page, source, device, variant,
            active_ms, depth, seen, clicked, clicks, submitted, created, present
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
        ON CONFLICT (view_id) DO UPDATE SET
            active_ms = GREATEST(a.active_ms, EXCLUDED.active_ms),
            depth = GREATEST(a.depth, EXCLUDED.depth),
            present = a.present | EXCLUDED.present,
            seen = a.seen | EXCLUDED.seen,
            clicked = a.clicked | EXCLUDED.clicked,
            clicks = GREATEST(a.clicks, EXCLUDED.clicks),
            submitted = a.submitted OR EXCLUDED.submitted,
            created = a.created OR EXCLUDED.created
        WHERE a.visit_id = EXCLUDED.visit_id AND a.page = EXCLUDED.page
          AND a.received_at > now() - interval '31 minutes'
    `)
	if err != nil {
		return fmt.Errorf("error preparing RecordMeasurement: %w", err)
	}
	c.RecordMeasurementStatement = stmt
	return nil
}

func (c *Client) RecordMeasurement(ctx context.Context, m vibe.Measurement) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "RecordMeasurement")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := c.RecordMeasurementStatement.ExecContext(cctx, m.ViewID, m.VisitID, m.Entry, m.Page, m.Source, m.Device, m.Variant,
		m.ActiveMS, m.Depth, m.Seen, m.Clicked, m.Clicks, m.Submitted, m.Created, m.Present)
	if err != nil {
		return fmt.Errorf("error recording measurement: %w", err)
	}
	return nil
}

// Assign a visit to a single local calendar window, even across midnight or
// DST. Include its remaining half hour and count repeat setup attempts once.
func (c *Client) prepareListMeasurementsStmt() error {
	stmt, err := c.DB.Prepare(`
        WITH dates_q AS (
            SELECT (now() AT TIME ZONE 'Europe/Oslo')::date + 1 - $2::integer AS until
        ), bounds_q AS (
            SELECT (a.until - $1::integer)::timestamp AT TIME ZONE 'Europe/Oslo' AS start_at,
                   a.until::timestamp AT TIME ZONE 'Europe/Oslo' AS end_at
            FROM dates_q a
        ), candidates_q AS (
            SELECT a.*, min(a.received_at) OVER (PARTITION BY a.visit_id) AS started
            FROM measurements a CROSS JOIN bounds_q b
            WHERE a.received_at >= b.start_at - interval '31 minutes'
              AND a.received_at < b.end_at + interval '31 minutes'
              AND ($3 = '' OR a.source = $3) AND ($4 = '' OR a.device = $4)
              AND ($5 = '' OR a.entry = $5)
        ), views_q AS (
            SELECT a.*, to_char(a.started AT TIME ZONE 'Europe/Oslo','YYYY-MM-DD') AS visit_day,
                   CASE a.variant WHEN 'start-v1-control' THEN 'control'
                                  WHEN 'start-v1-shortcut' THEN 'shortcut'
                                  ELSE nullif(a.variant, '') END AS arm,
                   CASE WHEN a.variant IN ('start-v1-control', 'start-v1-shortcut')
                        THEN a.variant END AS first_arm
            FROM candidates_q a CROSS JOIN bounds_q b
            WHERE a.started >= b.start_at AND a.started < b.end_at
              AND a.received_at < a.started + interval '31 minutes'
        ), masks_q AS (
            -- Expand the small set of distinct placement patterns, not every view.
            SELECT a.page, a.present, a.seen, a.clicked, count(*) AS views
            FROM views_q a
            GROUP BY a.page, a.present, a.seen, a.clicked
        )
        SELECT CASE WHEN grouping(a.entry)=0 THEN 'entry'
                    WHEN grouping(a.page)=0 THEN 'page'
                    WHEN grouping(a.source)=0 THEN 'source'
                    WHEN grouping(a.device)=0 THEN 'device'
                    WHEN grouping(a.arm)=0 OR grouping(a.first_arm)=0 THEN 'variant'
                    WHEN grouping(a.visit_day)=0 THEN 'day'
                    ELSE 'total' END AS kind,
               coalesce(a.entry,a.page,a.source,a.device,a.arm,a.first_arm,a.visit_day,'') AS label, 0 AS slot,
               count(DISTINCT a.visit_id),
               count(DISTINCT a.visit_id) FILTER (WHERE a.page='create'),
               count(DISTINCT a.visit_id) FILTER (WHERE a.submitted),
               count(DISTINCT a.visit_id) FILTER (WHERE a.created),
               count(*), coalesce(sum(a.active_ms),0), coalesce(sum(a.clicks),0),
               count(*) FILTER (WHERE a.depth>=25), count(*) FILTER (WHERE a.depth>=50),
               count(*) FILTER (WHERE a.depth>=75), count(*) FILTER (WHERE a.depth=100),
               -- Slot 5 is the Start room control, independent of its position.
               count(*) FILTER (WHERE a.page='create' AND a.seen & 32 <> 0),
               count(*) FILTER (WHERE a.page='create' AND a.clicked & 32 <> 0)
        FROM views_q a
        GROUP BY GROUPING SETS ((), (a.entry), (a.page), (a.source), (a.device), (a.arm), (a.first_arm), (a.visit_day))
        HAVING (grouping(a.arm)=1 OR a.arm IS NOT NULL)
           AND (grouping(a.first_arm)=1 OR a.first_arm IS NOT NULL)
        UNION ALL
        SELECT 'placement', a.page, b.slot, 0,0,0,0, sum(a.views)::bigint,0,0,0,0,0,0,
               coalesce(sum(a.views) FILTER (WHERE a.seen & (1 << b.slot) <> 0), 0)::bigint,
               coalesce(sum(a.views) FILTER (WHERE a.clicked & (1 << b.slot) <> 0), 0)::bigint
        FROM masks_q a CROSS JOIN generate_series(0,12) b(slot)
        WHERE a.present & (1 << b.slot) <> 0
        GROUP BY a.page,b.slot
        ORDER BY 1,4 DESC,2,3
    `)
	if err != nil {
		return fmt.Errorf("error preparing ListMeasurements: %w", err)
	}
	c.ListMeasurementsStatement = stmt
	return nil
}

func (c *Client) ListMeasurements(ctx context.Context, search vibe.MeasurementSearch) ([]vibe.MeasurementGroup, error) {
	span, ctx := tracing.StartSpanFromContext(ctx, "ListMeasurements")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := c.ListMeasurementsStatement.QueryContext(cctx, search.Days, search.Offset, search.Source, search.Device, search.Entry)
	if err != nil {
		return nil, fmt.Errorf("error querying measurements: %w", err)
	}
	defer rows.Close()
	groups := []vibe.MeasurementGroup{}
	for rows.Next() {
		var g vibe.MeasurementGroup
		err = rows.Scan(&g.Kind, &g.Label, &g.Slot, &g.Visits, &g.Setup, &g.Submitted, &g.Created, &g.Views, &g.ActiveMS, &g.Clicks,
			&g.Quarter, &g.Half, &g.ThreeQuarters, &g.End, &g.Impressions, &g.Clicked)
		if err != nil {
			return nil, fmt.Errorf("error scanning measurement group: %w", err)
		}
		groups = append(groups, g)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("error reading measurement groups: %w", err)
	}
	return groups, nil
}

// Keep maintenance bounded after downtime. Concurrent pods skip each
// other's claims and the receipt index lets the oldest rows go first.
// Physical row locations are used only inside this statement while locked.
func (c *Client) prepareDeleteExpiredMeasurementsStmt() error {
	stmt, err := c.DB.Prepare(`
        DELETE FROM measurements a WHERE a.ctid = ANY (ARRAY(
            SELECT b.ctid FROM measurements b
            WHERE b.received_at < now() - interval '60 days'
            ORDER BY b.received_at
            LIMIT 5000
            FOR UPDATE SKIP LOCKED
        ))
    `)
	if err != nil {
		return fmt.Errorf("error preparing DeleteExpiredMeasurements: %w", err)
	}
	c.DeleteExpiredMeasurementsStatement = stmt
	return nil
}

func (c *Client) DeleteExpiredMeasurements(ctx context.Context) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "DeleteExpiredMeasurements")
	defer span.End()
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := c.DeleteExpiredMeasurementsStatement.ExecContext(cctx)
	if err != nil {
		return fmt.Errorf("error deleting expired measurements: %w", err)
	}
	return nil
}
