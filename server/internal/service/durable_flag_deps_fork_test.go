package service

import (
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// setDurableFlag sets a durable flag on the provider. A durable gate reads as off while any flag it
// depends on is off (featureflags.DurableSeatsEnabled and the rest), so turning a flag on also turns
// on the flags it depends on.
func setDurableFlag(p *featureflag.StaticProvider, key string, on bool) {
	p.Set(key, featureflag.Rule{Default: on})
	if on {
		for _, dep := range featureflags.DurableDependencies()[key] {
			setDurableFlag(p, dep, true)
		}
	}
}
