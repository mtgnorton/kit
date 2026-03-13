package loglevel

import "testing"

func TestParse(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		tests := []struct {
			input string
			want  Level
		}{
			{input: "debug", want: Debug},
			{input: "INFO", want: Info},
			{input: " Warn ", want: Warn},
			{input: "error", want: Error},
		}

		for _, tt := range tests {
			got, err := Parse(tt.input)
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Fatalf("Parse(%q) = %q, want %q", tt.input, got, tt.want)
			}
		}
	})

	t.Run("invalid", func(t *testing.T) {
		if _, err := Parse("trace"); err == nil {
			t.Fatal("Parse(trace) should return error")
		}
	})
}

func TestEnabled(t *testing.T) {
	tests := []struct {
		level Level
		min   Level
		want  bool
	}{
		{level: Debug, min: Debug, want: true},
		{level: Debug, min: Info, want: false},
		{level: Info, min: Debug, want: true},
		{level: Warn, min: Info, want: true},
		{level: Error, min: Warn, want: true},
		{level: Info, min: Error, want: false},
		{level: Level("trace"), min: Info, want: false},
		{level: Info, min: Level("trace"), want: false},
	}

	for _, tt := range tests {
		got := tt.level.Enabled(tt.min)
		if got != tt.want {
			t.Fatalf("%q.Enabled(%q) = %v, want %v", tt.level, tt.min, got, tt.want)
		}
	}
}
