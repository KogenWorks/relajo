package runner

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const LaunchAliasEnvKey = "RELAJO_ALIAS_LAUNCH"

func launchAliasEnv(alias string) string {
	return LaunchAliasEnvKey + "=" + uuid.NewString() + ":" + alias
}

func (s *Store) BindLaunchAlias(ctx context.Context, marker, sessionID string) error {
	if marker == "" {
		return nil
	}
	launchID, alias, found := strings.Cut(marker, ":")
	if !found || launchID == "" {
		return fmt.Errorf("invalid %s %q: want <launch id>:<alias>", LaunchAliasEnvKey, marker)
	}
	claim, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO alias_launches (launch_id) VALUES (?)`, launchID)
	if err != nil {
		return err
	}
	claimed, err := claim.RowsAffected()
	if err != nil || claimed == 0 {
		return err
	}
	return s.SetAlias(ctx, alias, sessionID)
}
