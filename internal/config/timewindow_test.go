package config

import (
	"strings"
	"testing"
	"time"
)

// boundary is a spot-checked Active() probe: the window's state at hh:mm.
type boundary struct {
	hh, mm int
	want   bool
}

func TestParseTimeWindow_Cases(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
		checks  []boundary
	}{
		{name: "empty is unconfigured", input: "", checks: []boundary{
			// Unconfigured windows are always active.
			{0, 0, true}, {6, 0, true}, {12, 0, true}, {22, 0, true}, {23, 0, true},
		}},
		{name: "normal day window", input: "06:00-22:00", checks: []boundary{
			{0, 0, false},
			{5, 59, false},
			{6, 0, true}, // boundary inclusive on start
			{12, 0, true},
			{21, 59, true},
			{22, 0, false}, // boundary exclusive on end
			{23, 0, false},
		}},
		{name: "wraparound night window", input: "22:00-06:00", checks: []boundary{
			{21, 59, false}, // just before window opens
			{22, 0, true},   // window opens
			{23, 30, true},  // late night
			{0, 0, true},    // midnight
			{5, 59, true},   // last minute inside
			{6, 0, false},   // window closes
			{12, 0, false},  // midday outside
		}},
		{name: "minute precision", input: "06:30-22:45", checks: []boundary{
			{6, 29, false}, {6, 30, true}, {22, 44, true}, {22, 45, false},
		}},
		{name: "leading whitespace tolerated", input: " 06:00 - 22:00 ", checks: []boundary{
			{5, 59, false}, {6, 0, true}, {22, 0, false},
		}},
		{name: "missing dash", input: "06:00", wantErr: true},
		{name: "extra dash", input: "06:00-12:00-18:00", wantErr: true},
		{name: "non-numeric hour", input: "ab:00-22:00", wantErr: true},
		{name: "missing minutes", input: "0600-2200", wantErr: true},
		{name: "hour out of range", input: "24:00-06:00", wantErr: true},
		{name: "minute out of range", input: "06:60-22:00", wantErr: true},
		{name: "negative hour", input: "-1:00-22:00", wantErr: true},
		{name: "equal start and end", input: "12:00-12:00", wantErr: true},
		{name: "midnight equal", input: "00:00-00:00", wantErr: true},
		{name: "trailing junk in time", input: "06:00:00-22:00", wantErr: true},
		{name: "unknown range start", input: "xyz-fri 06:00-07:00", wantErr: true},
		{name: "unknown range end", input: "mon-xyz 06:00-07:00", wantErr: true},
		{name: "days without time", input: "mon-fri", wantErr: true},
		{name: "trailing comma", input: "06:00-07:00,", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, err := ParseTimeWindow(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseTimeWindow(%q) = %+v, want error", tc.input, w)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTimeWindow(%q) unexpected error: %v", tc.input, err)
			}
			if got, want := w.IsConfigured(), tc.input != ""; got != want {
				t.Errorf("IsConfigured() = %v, want %v", got, want)
			}
			for _, c := range tc.checks {
				ts := time.Date(2026, 1, 4, c.hh, c.mm, 0, 0, time.UTC) // a Sunday, so all-day masks cover the weekend
				if got := w.Active(ts); got != c.want {
					t.Errorf("Active(%02d:%02d) = %v, want %v", c.hh, c.mm, got, c.want)
				}
			}
		})
	}
}

func TestParseTimeWindow_Weekdays(t *testing.T) {
	// 2026-01-02 is a Friday.
	at := func(day, hh, mm int) time.Time { return time.Date(2026, 1, day, hh, mm, 0, 0, time.UTC) }
	tests := []struct {
		input string
		at    time.Time
		want  bool
	}{
		{"mon-fri 06:25-21:00, sat-sun 07:25-18:00", at(2, 20, 59), true},  // Fri evening
		{"mon-fri 06:25-21:00, sat-sun 07:25-18:00", at(3, 20, 59), false}, // Sat evening
		{"mon-fri 06:25-21:00, sat-sun 07:25-18:00", at(3, 7, 24), false},  // Sat, one minute early
		{"mon-fri 06:25-21:00, sat-sun 07:25-18:00", at(4, 7, 25), true},   // Sun
		{"mon-fri 06:25-21:00, sat-sun 07:25-18:00", at(5, 6, 25), true},   // Mon
		{"fri 22:00-02:00", at(3, 1, 59), true},                            // wraps into Saturday
		{"fri 22:00-02:00", at(2, 1, 0), false},                            // Fri 01:00 is Thursday's night
		{"fri 22:00-02:00", at(3, 22, 0), false},                           // no window starts on Saturday
		{"sun 22:00-02:00", at(5, 1, 59), true},                            // Sunday wraps into Monday
		{"sat-sun 00:00-00:00", at(3, 23, 59), true},                       // whole day
		{"sat-sun 00:00-00:00", at(5, 0, 0), false},
		{"sat 12:00-12:00", at(4, 11, 59), true},      // 24 hours from Saturday noon
		{"FRI-mon 10:00-11:00", at(4, 10, 30), true},  // case and wrap
		{"fri-mon 10:00-11:00", at(6, 10, 30), false}, // Tuesday
	}
	for _, tc := range tests {
		w, err := ParseTimeWindow(tc.input)
		if err != nil {
			t.Fatalf("ParseTimeWindow(%q): %v", tc.input, err)
		}
		if got := w.Active(tc.at); got != tc.want {
			t.Errorf("%q at %s = %v, want %v", tc.input, tc.at.Format("Mon 15:04"), got, tc.want)
		}
	}
}

func TestFileMonitorValidation_ActiveWindow(t *testing.T) {
	checks := []FileMonitorCheckConfig{
		{Path: "/data/news.mp3", MaxAgeMinutes: 30},
		{Path: "/data/weather.mp3", MaxAgeMinutes: 60},
	}
	tests := []struct {
		name    string
		enabled bool
		windows []string // ActiveWindow per check, in checks order
		// wantMsgs must all appear in the error; nil means validation passes.
		wantMsgs []string
	}{
		{name: "valid window", enabled: true, windows: []string{"06:00-22:00"}},
		{name: "empty window is always active", enabled: true, windows: []string{""}},
		// Specific reasons must survive into the user-facing message rather than
		// being collapsed to a generic "must be HH:MM-HH:MM". Without the verbatim
		// parser error, an operator hitting the equal-start/end case has no way
		// to tell what changed about the format and what to do about it.
		{name: "equal start and end", enabled: true, windows: []string{"12:00-12:00"}, wantMsgs: []string{"start and end are equal"}},
		{name: "hour out of range", enabled: true, windows: []string{"24:00-06:00"}, wantMsgs: []string{"out of range"}},
		{name: "garbage", enabled: true, windows: []string{"garbage"}, wantMsgs: []string{"expected [days ]HH:MM-HH:MM"}},
		// Multiple bad windows must produce distinct, indexed error labels -
		// otherwise an operator with two typos sees the same "active_window"
		// key twice and cannot tell which checks[] entry needs editing. The
		// label is the only way to locate the bad row when the parser message
		// alone (e.g. "out of range") is shared between checks.
		{
			name:     "two bad windows carry their index",
			enabled:  true,
			windows:  []string{"12:00-12:00", "24:00-06:00"},
			wantMsgs: []string{"checks[0].active_window", "checks[1].active_window"},
		},
		// Operators must see window-format errors during config load even with
		// the monitor turned off, otherwise enabling it later would fail with
		// confusing context.
		{name: "checked even when disabled", enabled: false, windows: []string{"12:00-12:00"}, wantMsgs: []string{"start and end are equal"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := minimalConfig()
			cfg.FileMonitor.Enabled = tt.enabled
			cfg.FileMonitor.Checks = nil
			for i, w := range tt.windows {
				c := checks[i]
				c.ActiveWindow = w
				cfg.FileMonitor.Checks = append(cfg.FileMonitor.Checks, c)
			}

			err := validate(cfg)
			if tt.wantMsgs == nil {
				if err != nil {
					t.Fatalf("validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validate() error = nil, want message containing %q", tt.wantMsgs)
			}
			for _, want := range tt.wantMsgs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q missing %q", err.Error(), want)
				}
			}
		})
	}
}
