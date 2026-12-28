package internalerror

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

func IsRoomRestricted(err error) bool {
	var dbError *pgconn.PgError
	restricted := errors.As(err, &dbError) && dbError.Code == "V0001"
	return restricted
}
