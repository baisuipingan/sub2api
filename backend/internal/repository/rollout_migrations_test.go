package repository

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestRolloutMigrationsOnlyReadLedger(t *testing.T) {
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("SELECT 1;")))
	for _, tc := range []struct {
		name, file, hash string
		valid            bool
	}{
		{"match", "001.sql", sum, true}, {"pending", "", "", false},
		{"changed", "001.sql", "other", false}, {"unknown", "002.sql", sum, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			rows := sqlmock.NewRows([]string{"filename", "checksum"})
			if tc.file != "" {
				rows.AddRow(tc.file, tc.hash)
			}
			mock.ExpectQuery("^SELECT filename, checksum FROM schema_migrations$").WillReturnRows(rows)
			err = verifyRolloutMigrations(context.Background(), db, fstest.MapFS{
				"001.sql": &fstest.MapFile{Data: []byte("\n SELECT 1;\n")},
			})
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
