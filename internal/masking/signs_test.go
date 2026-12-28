// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"slices"
	"testing"
)

var promotionalExamples = []string{
	"xx-promo-2207", "best-deals-4471", "crypto-win-88", "seo-rank-fast",
	"bestdeals", "CryptoKing", "reduceri2024", "promo2207@example.com",
	"newPromoCode", "PROMOȚII", "Glücksspiel", "Gagnez", "préstamo-gratis",
	"scommesse", "topcasino", "cheapbestdealsfast", "cryptoqueen",
}

func TestPromotionalWord(t *testing.T) {
	for _, value := range promotionalExamples {
		if got := Signs(value); !slices.Equal(got, []string{PromotionalWord}) {
			t.Errorf("Signs(%q) = %q", value, got)
		}
	}
	for _, value := range []string{
		"maria1987", "win.htut", "seo.yeon", "loan.nguyen", "winston", "darwin",
		"winfree", "george.best", "bonus", "ideals", "compromo", "dealership",
		"jane@casino-example.org", "jane@casino", "win.win.maw", "WinWin88", "win@free.org", "mycasinoclub",
	} {
		if got := Signs(value); got != nil {
			t.Errorf("Signs(%q) = %q", value, got)
		}
	}
}
