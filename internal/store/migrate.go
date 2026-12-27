package store

import (
	"context"
	"fmt"
	"os"
)

// MigrateOriginals copies legacy originals while their upload volume is mounted.
// Each row commits separately so an interrupted copy can be resumed.
func (s *Store) MigrateOriginals(ctx context.Context) error {
	items, err := s.List(ctx, "owner")
	if err != nil {
		return err
	}
	for _, a := range items {
		if a.Filepath == "" {
			continue
		}
		content, err := os.ReadFile(a.Filepath)
		if err != nil {
			return fmt.Errorf("read original for %s: %w", a.ID, err)
		}
		_, err = s.DB.Exec(ctx, `WITH moved AS (
			UPDATE appliances SET filepath='' WHERE id=$1 AND filepath=$2 RETURNING id
		) INSERT INTO manual_files(appliance_id,content) SELECT id,$3::bytea FROM moved`,
			a.ID, a.Filepath, content)
		if err != nil {
			return fmt.Errorf("copy original for %s: %w", a.ID, err)
		}
	}
	return nil
}
