package featureflags

import (
	"context"
	"testing"

	"github.com/TuPK/multica/server/pkg/featureflag"
)

// The Zalo channel is off until an operator turns it on, under the name the
// spec gives it.
func TestZaloChannelFlagDefaultsOff(t *testing.T) {
	if ZaloChannel != "zalo_channel" {
		t.Fatalf("key = %q, want zalo_channel", ZaloChannel)
	}
	ctx := context.Background()
	if ZaloChannelEnabled(ctx, featureflag.NewService(featureflag.NewStaticProvider())) {
		t.Fatal("zalo_channel is on by default")
	}
	if ZaloChannelEnabled(ctx, nil) {
		t.Fatal("zalo_channel is on without a flag service")
	}
	p := featureflag.NewStaticProvider()
	p.Set(ZaloChannel, featureflag.Rule{Default: true})
	if !ZaloChannelEnabled(ctx, featureflag.NewService(p)) {
		t.Fatal("zalo_channel does not turn on")
	}
}
