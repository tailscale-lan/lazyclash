package connections

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"slices"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestConnectionSortArchiveUsesObservedEndForDurationAndNewest(t *testing.T) {
	source := Source{Closed: true, Archive: Rows{
		{Connection: controller.Connection{ID: "reused", Start: time.Unix(60, 0)}, ClosedAt: time.Unix(62, 0)},
		{Connection: controller.Connection{ID: "reused", Start: time.Unix(20, 0)}, ClosedAt: time.Unix(28, 0)},
		{Connection: controller.Connection{ID: "long", Start: time.Unix(1, 0)}, ClosedAt: time.Unix(70, 0)},
		{Connection: controller.Connection{ID: "invalid", Start: time.Unix(90, 0)}, ClosedAt: time.Unix(80, 0)},
	}}
	for _, test := range []struct {
		order    Sort
		reversed bool
		starts   []int64
	}{
		{ByDuration, false, []int64{1, 20, 60, 90}},
		{ByDuration, true, []int64{60, 20, 1, 90}},
		{ByNewest, false, []int64{90, 1, 60, 20}},
		{ByNewest, true, []int64{20, 60, 1, 90}},
	} {
		var starts []int64
		rows, err := source.Filter(Filter{}, test.order, test.reversed)
		testutil.NoError(t, err)
		for i := range rows {
			starts = append(starts, rows.At(i).Start.Unix())
		}
		if !slices.Equal(starts, test.starts) {
			t.Fatalf("%s reversed=%t: starts %v, want %v", test.order.Label(false, i18n.Localizer{}, widget.BasicIcons), test.reversed, starts, test.starts)
		}
	}
}
