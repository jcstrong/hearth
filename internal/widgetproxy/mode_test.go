package widgetproxy

import (
	"net/http/httptest"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

// The size page address carries the colour mode; night is passed through and
// anything unknown still falls back to light.
func TestNormParamsMode(t *testing.T) {
	cases := map[string]uikit.Mode{"night": uikit.ModeNight, "dark": uikit.ModeDark, "light": uikit.ModeLight, "": uikit.ModeLight, "blue": uikit.ModeLight}
	for q, want := range cases {
		r := httptest.NewRequest("GET", "/w/app/page?mode="+q+"&device=phone&size=m&v=7", nil)
		mode, device, size, v := normParams(r)
		if mode != want || device != "phone" || size != "m" || v != "7" {
			t.Errorf("mode=%q: got %v %s %s %s, want %v phone m 7", q, mode, device, size, v, want)
		}
	}
}
