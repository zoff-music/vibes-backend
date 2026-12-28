package database

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/zoff-music/vibes-backend/vibe"
)

func TestListAdminListeners(t *testing.T) {
	url := os.Getenv("VIBES_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VIBES_TEST_DATABASE_URL is required for Postgres integration tests")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = db.ExecContext(ctx, `
 CREATE TEMP TABLE rooms(id text,name text);
 CREATE TEMP TABLE sessions(id text,name text);
 CREATE TEMP TABLE room_users(id text,room_id text,is_active_listener bool,is_cast_receiver bool,cast_owner_id text,last_seen_at timestamp,listener_client text default 'unknown',listener_device text default 'unknown',primary key(id,room_id));
 INSERT INTO rooms VALUES ('a','Alpha'),('b','Beta');
 INSERT INTO sessions VALUES ('owner','Alex');
 INSERT INTO room_users VALUES
 ('receiver','b',false,true,'owner',now() at time zone 'UTC'),
 ('inactive','a',false,false,null,now() at time zone 'UTC'),
 ('old','a',true,false,null,(now() at time zone 'UTC')-interval '1 minute'),
 ('visitor','b',true,false,null,now() at time zone 'UTC');`)
	if err != nil {
		t.Fatal(err)
	}
	c := Client{DB: db}
	err = c.prepareUpdateParticipantStmt()
	if err != nil {
		t.Fatal(err)
	}
	defer c.UpdateParticipantStatement.Close()
	for _, connection := range []vibe.ListenerConnection{{Client: vibe.ListenerWeb, Device: vibe.DeviceLinux}, {Client: vibe.ListenerDesktop, Device: vibe.DeviceWindows}} {
		err = c.UpdateParticipant(ctx, "a", "owner", true, false, "", connection)
		if err != nil {
			t.Fatal(err)
		}
	}
	err = c.prepareListAdminListenersStmt()
	if err != nil {
		t.Fatal(err)
	}
	defer c.ListAdminListenersStatement.Close()
	type pageTest struct {
		name            string
		from, to, count int
		first           vibe.AdminListener
	}
	tests := []pageTest{
		{"first", 0, 0, 1, vibe.AdminListener{Device: vibe.DeviceWindows, Name: "Alex", RoomID: "a", RoomName: "Alpha", Client: vibe.ListenerDesktop}},
		{"cast owner", 1, 15, 2, vibe.AdminListener{Device: vibe.DeviceUnknown, Name: "Alex", RoomID: "b", RoomName: "Beta", Client: vibe.ListenerCast}},
		{"missing name", 2, 16, 1, vibe.AdminListener{Device: vibe.DeviceUnknown, Name: "Listener", RoomID: "b", RoomName: "Beta", Client: vibe.ListenerUnknown}},
		{"past end", 3, 17, 0, vibe.AdminListener{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, err := c.ListAdminListeners(ctx, tt.from, tt.to)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != 3 || page.Count != tt.count || page.Entries == nil || page.From != tt.from || page.To != tt.from+max(tt.count-1, 0) || (tt.count > 0 && page.Entries[0] != tt.first) {
				t.Fatalf("unexpected page: %+v", page)
			}
		})
	}
}
