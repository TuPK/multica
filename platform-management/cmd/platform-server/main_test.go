package main

import (
	"testing"

	"github.com/TuPK/multica/platform-management/internal/config"
	"github.com/TuPK/multica/platform-management/internal/pricechange"
)

func TestPriceSettingsComeFromTheConfiguration(t *testing.T) {
	var cfg config.Config
	cfg.Price = config.Price{NoticeDays: 12, ConfirmPct: 34, Max: 56}
	want := pricechange.Settings{NoticeDays: 12, ConfirmPct: 34, Max: 56}
	if got := priceSettings(cfg); got != want {
		t.Fatalf("priceSettings = %+v, want %+v", got, want)
	}
}
