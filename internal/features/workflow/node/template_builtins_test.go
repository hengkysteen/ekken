package node

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func withFixedNow(t *testing.T, fixed time.Time) {
	t.Helper()
	prev := nowFunc
	nowFunc = func() time.Time { return fixed }
	t.Cleanup(func() { nowFunc = prev })
}

func TestParseTemplate_EkDatetimePresets(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	// Friday, 18 December 2026 05:06:09.042 +07:00
	fixed := time.Date(2026, time.December, 18, 5, 6, 9, 42*int(time.Millisecond), wib)
	withFixedNow(t, fixed)

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{name: "bare default iso", template: "{{ ek_datetime }}", want: "2026-12-18T05:06:09+07:00"},
		{name: "bare no spaces", template: "{{ek_datetime}}", want: "2026-12-18T05:06:09+07:00"},
		{name: "preset iso", template: "{{ ek_datetime.iso }}", want: "2026-12-18T05:06:09+07:00"},
		{name: "preset ISO uppercase", template: "{{ ek_datetime.ISO }}", want: "2026-12-18T05:06:09+07:00"},
		{name: "preset date", template: "{{ ek_datetime.date }}", want: "2026-12-18"},
		{name: "preset time", template: "{{ ek_datetime.time }}", want: "05:06:09"},
		{name: "preset datetime", template: "{{ ek_datetime.datetime }}", want: "2026-12-18 05:06:09"},
		{name: "preset file", template: "{{ ek_datetime.file }}", want: "2026-12-18_05-06-09"},
		{name: "preset unix", template: "{{ ek_datetime.unix }}", want: fmt.Sprintf("%d", fixed.Unix())},
		{name: "preset unix_ms", template: "{{ ek_datetime.unix_ms }}", want: fmt.Sprintf("%d", fixed.UnixMilli())},
		{name: "preset year", template: "{{ ek_datetime.year }}", want: "2026"},
		{name: "preset month", template: "{{ ek_datetime.month }}", want: "12"},
		{name: "preset day", template: "{{ ek_datetime.day }}", want: "18"},
		{name: "preset hour", template: "{{ ek_datetime.hour }}", want: "05"},
		{name: "preset minute", template: "{{ ek_datetime.minute }}", want: "06"},
		{name: "preset second", template: "{{ ek_datetime.second }}", want: "09"},
		{name: "preset weekday", template: "{{ ek_datetime.weekday }}", want: "Friday"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseTemplate(tt.template, nil); got != tt.want {
				t.Errorf("ParseTemplate(%q) = %q, want %q", tt.template, got, tt.want)
			}
		})
	}
}

func TestParseTemplate_EkDatetimeCustomFormats(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	// Wednesday, 5 August 2026 17:04:09.042 +07:00
	fixed := time.Date(2026, time.August, 5, 17, 4, 9, 42*int(time.Millisecond), wib)
	withFixedNow(t, fixed)

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{name: "dd-mm-yyyy", template: "{{ ek_datetime.dd-mm-yyyy }}", want: "05-08-2026"},
		{name: "yyyy-mm-dd", template: "{{ ek_datetime.yyyy-mm-dd }}", want: "2026-08-05"},
		{name: "mm/dd/yyyy", template: "{{ ek_datetime.mm/dd/yyyy }}", want: "08/05/2026"},
		{name: "dd.mm.yyyy", template: "{{ ek_datetime.dd.mm.yyyy }}", want: "05.08.2026"},
		{name: "yyyymmdd", template: "{{ ek_datetime.yyyymmdd }}", want: "20260805"},
		{name: "yy-mm-dd", template: "{{ ek_datetime.yy-mm-dd }}", want: "26-08-05"},
		{name: "d/m/yyyy single digit", template: "{{ ek_datetime.d/m/yyyy }}", want: "5/8/2026"},
		{name: "HH:mm:ss", template: "{{ ek_datetime.HH:mm:ss }}", want: "17:04:09"},
		{name: "HH:mm", template: "{{ ek_datetime.HH:mm }}", want: "17:04"},
		{name: "hh:mm A", template: "{{ ek_datetime.hh:mm A }}", want: "05:04 PM"},
		{name: "h:m a", template: "{{ ek_datetime.h:m a }}", want: "5:4 pm"},
		{name: "HHmmss", template: "{{ ek_datetime.HHmmss }}", want: "170409"},
		{name: "HH:mm:ss.SSS", template: "{{ ek_datetime.HH:mm:ss.SSS }}", want: "17:04:09.042"},
		{name: "combined date and time with smart mm", template: "{{ ek_datetime.dd-mm-yyyy HH:mm:ss }}", want: "05-08-2026 17:04:09"},
		{name: "filename safe combined smart mm", template: "{{ ek_datetime.yyyy-mm-dd_HH-mm-ss }}", want: "2026-08-05_17-04-09"},
		{name: "short date plus time smart mm", template: "{{ ek_datetime.dd-mm HH:mm }}", want: "05-08 17:04"},
		{name: "iso T boundary smart mm", template: "{{ ek_datetime.yyyy-mmTHH:mm }}", want: "2026-08T17:04"},
		{name: "iso full custom with Z", template: "{{ ek_datetime.yyyy-mm-ddTHH:mm:ssZ }}", want: "2026-08-05T17:04:09+07:00"},
		{name: "compact offset ZZ", template: "{{ ek_datetime.yyyy-mm-dd HH:mm ZZ }}", want: "2026-08-05 17:04 +0700"},
		{name: "month names and weekday", template: "{{ ek_datetime.dddd, dd MMMM yyyy }}", want: "Wednesday, 05 August 2026"},
		{name: "short names", template: "{{ ek_datetime.ddd, d MMM yy }}", want: "Wed, 5 Aug 26"},
		{name: "standalone MM is month", template: "{{ ek_datetime.MM }}", want: "08"},
		{name: "standalone mm is minute", template: "{{ ek_datetime.mm }}", want: "04"},
		{name: "escaped literals single quotes", template: "{{ ek_datetime.'report_'yyyy-mm-dd }}", want: "report_2026-08-05"},
		{name: "escaped literals brackets", template: "{{ ek_datetime.yyyy-mm-dd[T]HH:mm }}", want: "2026-08-05T17:04"},
		{name: "digits in literal untouched", template: "{{ ek_datetime.2026_dd-mm-yyyy }}", want: "2026_05-08-2026"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseTemplate(tt.template, nil); got != tt.want {
				t.Errorf("ParseTemplate(%q) = %q, want %q", tt.template, got, tt.want)
			}
		})
	}
}

func TestParseTemplate_EkDatetimeOffsetsAndTimezones(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	// 2026-12-18 05:16:13 +07:00 (= 2026-12-17 22:16:13 UTC)
	fixed := time.Date(2026, time.December, 18, 5, 16, 13, 0, wib)
	withFixedNow(t, fixed)

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{name: "plus 7 days", template: "{{ ek_datetime.+7d.dd-mm-yyyy }}", want: "25-12-2026"},
		{name: "minus 1 day", template: "{{ ek_datetime.-1d.date }}", want: "2026-12-17"},
		{name: "plus 1 week", template: "{{ ek_datetime.+1w.yyyy-mm-dd }}", want: "2026-12-25"},
		{name: "plus 1 month", template: "{{ ek_datetime.+1M.yyyy-mm-dd }}", want: "2027-01-18"},
		{name: "minus 1 year", template: "{{ ek_datetime.-1y.yyyy }}", want: "2025"},
		{name: "plus 2 hours", template: "{{ ek_datetime.+2h.HH:mm }}", want: "07:16"},
		{name: "minus 30 minutes", template: "{{ ek_datetime.-30m.HH:mm }}", want: "04:46"},
		{name: "plus 15 seconds", template: "{{ ek_datetime.+15s.HH:mm:ss }}", want: "05:16:28"},
		{name: "compound offset", template: "{{ ek_datetime.+1d2h.datetime }}", want: "2026-12-19 07:16:13"},
		{name: "offset without format defaults iso", template: "{{ ek_datetime.+1d }}", want: "2026-12-19T05:16:13+07:00"},
		{name: "utc timezone", template: "{{ ek_datetime.yyyy-mm-dd HH:mm@UTC }}", want: "2026-12-17 22:16"},
		{name: "utc timezone bare format", template: "{{ ek_datetime.@UTC }}", want: "2026-12-17T22:16:13Z"},
		{name: "fixed offset timezone", template: "{{ ek_datetime.HH:mm@+09:00 }}", want: "07:16"},
		{name: "negative fixed offset", template: "{{ ek_datetime.yyyy-mm-dd HH:mm@-05:00 }}", want: "2026-12-17 17:16"},
		{name: "offset plus utc timezone", template: "{{ ek_datetime.+1d.yyyy-mm-dd HH:mm@UTC }}", want: "2026-12-18 22:16"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseTemplate(tt.template, nil); got != tt.want {
				t.Errorf("ParseTemplate(%q) = %q, want %q", tt.template, got, tt.want)
			}
		})
	}
}

func TestParseTemplate_EkDatetimeInvalidPreserved(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	withFixedNow(t, time.Date(2026, time.December, 18, 5, 16, 13, 0, wib))

	invalid := []string{
		"{{ ek_datetime. }}",
		"{{ ek_datetime.invalid_arg }}",
		"{{ ek_datetime.foobar }}",
		"{{ ek_datetime.T }}",
		"{{ ek_datetime.--- }}",
		"{{ ek_datetime.'unclosed }}",
		"{{ ek_datetime.[unclosed }}",
		"{{ ek_datetime.+7x.dd-mm-yyyy }}",
		"{{ ek_datetime.+7d. }}",
		"{{ ek_datetime.date@Invalid/Timezone }}",
		"{{ ek_datetime.date@+99:00 }}",
		"{{ ek_unknown.foo }}",
	}

	for _, tpl := range invalid {
		t.Run(tpl, func(t *testing.T) {
			if got := ParseTemplate(tpl, nil); got != tpl {
				t.Errorf("ParseTemplate(%q) = %q, want unchanged", tpl, got)
			}
		})
	}
}

func TestParseTemplate_EkDatetimeWithOtherTemplates(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	withFixedNow(t, time.Date(2026, time.December, 18, 5, 16, 13, 0, wib))

	os.Setenv("EK_TEST_DIR", "/tmp/exports")
	defer os.Unsetenv("EK_TEST_DIR")

	oldResolver := CredentialResolver
	CredentialResolver = func(key string) (string, error) {
		if key == "cred.TOKEN" {
			return "tok_123", nil
		}
		return "", fmt.Errorf("not found")
	}
	defer func() { CredentialResolver = oldResolver }()

	vars := map[string]interface{}{
		"report": "sales",
		"seq":    2,
	}

	got := ParseTemplate(
		"{{ env.EK_TEST_DIR }}/{{ report }}_{{ ek_datetime.dd-mm-yyyy }}_{{ seq + 1 }}_{{ cred.TOKEN }}.pdf",
		vars,
	)
	want := "/tmp/exports/sales_18-12-2026_3_tok_123.pdf"
	if got != want {
		t.Errorf("ParseTemplate() = %q, want %q", got, want)
	}
}

func TestBuiltinVariableSpecs(t *testing.T) {
	specs := BuiltinVariableSpecs()
	if len(specs) < 2 {
		t.Fatalf("expected at least 2 built-in variable specs, got %d", len(specs))
	}
	if specs[0].Name != "ek_datetime" {
		t.Errorf("first spec name = %q, want %q", specs[0].Name, "ek_datetime")
	}
	if specs[0].Syntax != "{{ ek_datetime.dd-mm-yyyy }}" {
		t.Errorf("first spec syntax = %q, want %q", specs[0].Syntax, "{{ ek_datetime.dd-mm-yyyy }}")
	}
	if len(specs[0].Examples) == 0 {
		t.Errorf("expected ek_datetime to include examples")
	}
	if specs[1].Name != "ek_random" {
		t.Errorf("second spec name = %q, want %q", specs[1].Name, "ek_random")
	}
	if specs[1].Syntax != "{{ ek_random.8 }}" {
		t.Errorf("second spec syntax = %q, want %q", specs[1].Syntax, "{{ ek_random.8 }}")
	}
	if len(specs[1].Examples) == 0 {
		t.Errorf("expected ek_random to include examples")
	}
}

func assertAllInCharset(t *testing.T, val, charset string) {
	t.Helper()
	for i := 0; i < len(val); i++ {
		if !strings.ContainsRune(charset, rune(val[i])) {
			t.Fatalf("unexpected character %q in %q (allowed: %q)", val[i], val, charset)
		}
	}
}

func TestParseTemplate_EkRandomCharsetsAndLengths(t *testing.T) {
	tests := []struct {
		name    string
		tpl     string
		wantLen int
		charset string
	}{
		{name: "bare default", tpl: "{{ ek_random }}", wantLen: 8, charset: charsetAlnumLower},
		{name: "shorthand length 12", tpl: "{{ ek_random.12 }}", wantLen: 12, charset: charsetAlnumLower},
		{name: "alnum default", tpl: "{{ ek_random.alnum }}", wantLen: 8, charset: charsetAlnumLower},
		{name: "alnum custom", tpl: "{{ ek_random.alnum.10 }}", wantLen: 10, charset: charsetAlnumLower},
		{name: "string default", tpl: "{{ ek_random.string }}", wantLen: 8, charset: charsetAlnumMixed},
		{name: "string custom", tpl: "{{ ek_random.string.16 }}", wantLen: 16, charset: charsetAlnumMixed},
		{name: "alpha default", tpl: "{{ ek_random.alpha }}", wantLen: 8, charset: charsetAlphaMixed},
		{name: "alpha custom", tpl: "{{ ek_random.alpha.5 }}", wantLen: 5, charset: charsetAlphaMixed},
		{name: "lower custom", tpl: "{{ ek_random.lower.6 }}", wantLen: 6, charset: charsetAlphaLower},
		{name: "upper custom", tpl: "{{ ek_random.upper.6 }}", wantLen: 6, charset: charsetAlphaUpper},
		{name: "number default", tpl: "{{ ek_random.number }}", wantLen: 6, charset: charsetDigits},
		{name: "number custom", tpl: "{{ ek_random.number.4 }}", wantLen: 4, charset: charsetDigits},
		{name: "digits alias", tpl: "{{ ek_random.digits.8 }}", wantLen: 8, charset: charsetDigits},
		{name: "hex default", tpl: "{{ ek_random.hex }}", wantLen: 16, charset: charsetHexLower},
		{name: "hex custom", tpl: "{{ ek_random.hex.32 }}", wantLen: 32, charset: charsetHexLower},
		{name: "max length 256", tpl: "{{ ek_random.256 }}", wantLen: 256, charset: charsetAlnumLower},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseTemplate(tt.tpl, nil)
			if len(got) != tt.wantLen {
				t.Fatalf("ParseTemplate(%q) len = %d (%q), want %d", tt.tpl, len(got), got, tt.wantLen)
			}
			assertAllInCharset(t, got, tt.charset)
		})
	}
}

func TestParseTemplate_EkRandomRangeBoolPick(t *testing.T) {
	t.Run("shorthand range", func(t *testing.T) {
		for range 50 {
			got := ParseTemplate("{{ ek_random.10-20 }}", nil)
			n, err := strconv.Atoi(got)
			if err != nil || n < 10 || n > 20 {
				t.Fatalf("got %q, want integer in [10, 20]", got)
			}
		}
	})

	t.Run("int range", func(t *testing.T) {
		for range 50 {
			got := ParseTemplate("{{ ek_random.int.0-5 }}", nil)
			n, err := strconv.Atoi(got)
			if err != nil || n < 0 || n > 5 {
				t.Fatalf("got %q, want integer in [0, 5]", got)
			}
		}
	})

	t.Run("single value range", func(t *testing.T) {
		if got := ParseTemplate("{{ ek_random.42-42 }}", nil); got != "42" {
			t.Fatalf("got %q, want %q", got, "42")
		}
	})

	t.Run("bool", func(t *testing.T) {
		for range 30 {
			got := ParseTemplate("{{ ek_random.bool }}", nil)
			if got != "true" && got != "false" {
				t.Fatalf("got %q, want true or false", got)
			}
		}
	})

	t.Run("pick from list", func(t *testing.T) {
		allowed := map[string]bool{"red": true, "green": true, "blue": true}
		for range 30 {
			got := ParseTemplate("{{ ek_random.pick.red,green,blue }}", nil)
			if !allowed[got] {
				t.Fatalf("got %q, want one of red/green/blue", got)
			}
		}
	})

	t.Run("multiple placeholders generate independent values", func(t *testing.T) {
		got := ParseTemplate("{{ ek_random.16 }}-{{ ek_random.16 }}", nil)
		parts := strings.Split(got, "-")
		if len(parts) != 2 || len(parts[0]) != 16 || len(parts[1]) != 16 {
			t.Fatalf("unexpected format: %q", got)
		}
		if parts[0] == parts[1] {
			t.Fatalf("expected two independent 16-char random values, both were %q", parts[0])
		}
	})
}

func TestParseTemplate_EkRandomInvalidPreserved(t *testing.T) {
	invalid := []string{
		"{{ ek_random. }}",
		"{{ ek_random.0 }}",
		"{{ ek_random.257 }}",
		"{{ ek_random.unknown }}",
		"{{ ek_random.number.0 }}",
		"{{ ek_random.number.abc }}",
		"{{ ek_random.hex. }}",
		"{{ ek_random.100-10 }}",
		"{{ ek_random.int }}",
		"{{ ek_random.int.abc }}",
		"{{ ek_random.bool.extra }}",
		"{{ ek_random.pick }}",
		"{{ ek_random.pick. }}",
	}

	for _, tpl := range invalid {
		t.Run(tpl, func(t *testing.T) {
			if got := ParseTemplate(tpl, nil); got != tpl {
				t.Errorf("ParseTemplate(%q) = %q, want unchanged", tpl, got)
			}
		})
	}
}
