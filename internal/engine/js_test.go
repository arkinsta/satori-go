// SPDX-License-Identifier: MPL-2.0

package engine

import "testing"

func TestToFixed(t *testing.T) {
	for _, c := range []struct {
		n      float64
		digits int
		want   string
	}{
		{0.125, 2, "0.13"}, {-0.125, 2, "-0.13"}, {0.5, 0, "1"}, {2.5, 0, "3"}, {1.005, 2, "1.00"}, {1.45, 1, "1.4"},
		{0, 2, "0.00"}, {-0.001, 2, "-0.00"}, {1e21, 2, "1e+21"}, {123.456, 1, "123.5"}, {1 << 40, 1, "1099511627776.0"},
	} {
		if got := toFixed(c.n, c.digits); got != c.want {
			t.Errorf("(%v).toFixed(%d) = %s, want %s", c.n, c.digits, got, c.want)
		}
	}
}
