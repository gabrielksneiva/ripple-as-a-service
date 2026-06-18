package amount

import (
	"strconv"
	"testing"
)

func TestParseXRPToDrops(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "one XRP", input: "1", want: "1000000"},
		{name: "one drop", input: "0.000001", want: "1"},
		{name: "comma decimal", input: "0,05", want: "50000"},
		{name: "trailing decimals", input: "12.340000", want: "12340000"},
		{name: "zero", input: "0", wantErr: true},
		{name: "negative", input: "-1", wantErr: true},
		{name: "too many decimals", input: "0.0000001", wantErr: true},
		{name: "mixed separators dot then comma", input: "1.0,5", wantErr: true},
		{name: "mixed separators comma then dot", input: "1,0.5", wantErr: true},
		{name: "scientific notation rejected", input: "1e3", wantErr: true},
		{name: "empty", input: "", wantErr: true},
		{name: "letters", input: "abc", wantErr: true},
		{name: "exceeds max native amount", input: "100000000000000001", wantErr: true},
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

func FuzzParseXRPToDrops(f *testing.F) {
	for _, seed := range []string{
		"0,05",
		"0.05",
		"1",
		"0.000001",
		"1,0.5",
		"1.0,5",
		"0.0000001",
		"-1",
		"1e3",
		"",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input string) {
		drops, err := ParseXRPToDrops(input)
		if err != nil {
			return
		}
		parsed, err := strconv.ParseUint(drops, 10, 64)
		if err != nil {
			t.Fatalf("accepted amount returned non-uint drops %q: %v", drops, err)
		}
		if parsed == 0 {
			t.Fatalf("accepted amount returned zero drops")
		}
		if _, err := DropsToXRP(drops); err != nil {
			t.Fatalf("accepted amount returned drops that cannot convert back to XRP: %q: %v", drops, err)
		}
	})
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

func TestDropsToXRPRejectsInvalidDrops(t *testing.T) {
	tests := []string{"", "-1", "1.5", "abc", "100000000000000001"}
	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			if _, err := DropsToXRP(input); err == nil {
				t.Fatalf("expected error for %q", input)
			}
		})
	}
}
