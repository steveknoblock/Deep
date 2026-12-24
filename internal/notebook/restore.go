package notebook

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
)

// Restore passes one batch of a backup file to Hatcheck. Hatcheck decides
// what may be restored; Deep only tells it what its relations mean: which
// ones say a document continues another, and which are on/off switches.
// Nothing is written unless apply is true.
func (s *Service) Restore(ctx context.Context, auth hatcheckclient.AuthContext, batch []byte, apply bool) (json.RawMessage, error) {
	query := url.Values{
		"continues": {RelSupersedes, legacyRelSupersedes},
		"toggles":   {RelArchivedIn, RelArchived, legacyRelArchived},
	}
	if !apply {
		query.Set("dry_run", "1")
	}
	report, err := s.Hatcheck.Restore(ctx, auth, query, batch)
	if err != nil {
		return nil, fmt.Errorf("restoring: %w", err)
	}
	return report, nil
}
