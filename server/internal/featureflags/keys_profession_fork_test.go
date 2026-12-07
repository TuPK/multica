package featureflags

import (
	"context"
	"testing"

	"github.com/TuPK/multica/server/pkg/featureflag"
)

// The profession packs are off until an operator turns them on, under the name
// the spec gives the flag and the FF_ name an operator sets.
func TestProfessionPacksOffByDefault(t *testing.T) {
	if ProfessionPacks != "profession_packs" {
		t.Fatalf("key = %q, want profession_packs", ProfessionPacks)
	}
	ctx := context.Background()
	if ProfessionPacksEnabled(ctx, featureflag.NewService(featureflag.NewStaticProvider())) {
		t.Fatal("profession_packs is on by default")
	}

	envOn := featureflag.NewService(featureflag.NewEnvProvider("FF_"))
	t.Setenv("FF_PROFESSION_PACKS", "true")
	if !ProfessionPacksEnabled(ctx, envOn) {
		t.Error("FF_PROFESSION_PACKS=true did not turn profession packs on")
	}
	t.Setenv("FF_PROFESSION_PACKS", "off")
	if ProfessionPacksEnabled(ctx, envOn) {
		t.Error("FF_PROFESSION_PACKS=off left profession packs on")
	}
}

// The clients read the flag from the published set, off by default and on when
// the server turns it on.
func TestProfessionPacksPublishedToFrontend(t *testing.T) {
	ctx := context.Background()
	off := EvaluateFrontendPublicFlags(ctx, featureflag.NewService(featureflag.NewStaticProvider()))
	v, ok := off[ProfessionPacks]
	if !ok {
		t.Fatal("profession_packs is not published to the clients")
	}
	if v {
		t.Fatal("profession_packs is published on by default")
	}

	sp := featureflag.NewStaticProvider()
	sp.Set(ProfessionPacks, featureflag.Rule{Default: true})
	on := EvaluateFrontendPublicFlags(ctx, featureflag.NewService(sp))
	if !on[ProfessionPacks] {
		t.Fatal("profession_packs is not published on when the server turns it on")
	}
}
