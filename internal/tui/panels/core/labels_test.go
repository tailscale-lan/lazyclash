package core

import (
	"testing"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestStageLabelUsesProgressID(t *testing.T) {
	locale := i18n.New(i18n.Chinese)
	for _, tc := range []struct{ stage, want string }{
		{"geodata", "正在准备 GeoData"},
		{"restart", "正在重启并检查就绪状态"},
		{"rollback", "正在恢复原内核及服务状态"},
		{"\x1b[31mcustom\x1b[0m\n", "custom"},
	} {
		if got := StageLabel(locale, tc.stage); got != tc.want {
			t.Errorf("stage %q gave %q, want %q", tc.stage, got, tc.want)
		}
	}
}
