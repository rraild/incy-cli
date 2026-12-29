package bridge

import "testing"

func TestPingResult(t *testing.T) {
	for _, tc := range []struct {
		ms           int64
		msg, wantErr string
	}{
		{27, "", ""},
		{9999, "", ""},
		{10000, "", "ping failed (no latency reported)"},
		{10000, "Head https://example.org/?private=value: failed", "ping failed (no latency reported)"},
		{0, "", "ping failed (no latency reported)"},
		{-1, "invalid config", "invalid config"},
	} {
		ms, err := pingResult(tc.ms, tc.msg)
		if tc.wantErr == "" {
			if err != nil || ms != tc.ms {
				t.Errorf("latency %d: got %d, %v", tc.ms, ms, err)
			}
		} else if ms != 0 || err == nil || err.Error() != tc.wantErr {
			t.Errorf("failure %d: got %d, %v", tc.ms, ms, err)
		}
	}
}
