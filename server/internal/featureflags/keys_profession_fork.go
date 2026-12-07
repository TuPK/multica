package featureflags

import (
	"context"

	"github.com/TuPK/multica/server/pkg/featureflag"
)

// ProfessionPacks gates the profession packs (docs/specs/profession-packs). Off
// by default; FF_PROFESSION_PACKS=true turns it on for a deployment. It is a
// GLOBAL switch. The pack features read it as they land; until then turning it
// on changes nothing a user can see.
const ProfessionPacks = "profession_packs"

// professionFrontendFlags are published to the web and desktop clients, so their
// views can gate the pack screens. A missing key reads as off on the client.
var professionFrontendFlags = []string{ProfessionPacks}

// ProfessionPacksEnabled reports whether the profession_packs flag is on. It is
// off unless an operator turns it on.
func ProfessionPacksEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, ProfessionPacks, false)
}
