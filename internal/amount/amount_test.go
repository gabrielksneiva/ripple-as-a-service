package amount

import "testing"

func TestParseXRPToDrops(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "one XRP", input: "1", want: "1000000"},
		{name: "one drop", input: "0.000001", want: "1"},
		{name: "trailing decimals", input: "12.340000", want: "12340000"},
		{name: "zero", input: "0", wantErr: true},
		{name: "negative", input: "-1", wantErr: true},
		{name: "too many decimals", input: "0.0000001", wantErr: true},
		{name: "scientific notation rejected", input: "1e3", wantErr: true},
		{name: "empty", input: "", wantErr: true},
		{name: "letters", input: "abc", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseXRPToDrops(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}

func TestDropsToXRP(t *testing.T) {
	got, err := DropsToXRP("1234567")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "1.234567" {
		t.Fatalf("got %q", got)
	}
}
