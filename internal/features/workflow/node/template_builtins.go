package node

import (
	crand "crypto/rand"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// BuiltinVariableExample documents a concrete usage pattern and sample output.
type BuiltinVariableExample struct {
	Syntax      string `json:"syntax"`
	Description string `json:"description"`
	Example     string `json:"example"`
}

// BuiltinVariableSpec describes a built-in template variable exposed to the workflow editor.
type BuiltinVariableSpec struct {
	Name        string                   `json:"name"`
	Label       string                   `json:"label"`
	Syntax      string                   `json:"syntax"`
	Description string                   `json:"description"`
	Notes       []string                 `json:"notes,omitempty"`
	Examples    []BuiltinVariableExample `json:"examples,omitempty"`
}

type builtinVariable struct {
	spec    BuiltinVariableSpec
	resolve func(arg string, hasArg bool) (string, bool)
}

// nowFunc and randReader allow deterministic injection in unit tests.
var (
	nowFunc             = time.Now
	randReader io.Reader = crand.Reader
)

const (
	defaultRandomLength    = 8
	defaultRandomNumberLen = 6
	defaultRandomHexLen    = 16
	maxRandomLength        = 256

	charsetAlnumLower = "abcdefghijklmnopqrstuvwxyz0123456789"
	charsetAlnumMixed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	charsetAlphaMixed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	charsetAlphaLower = "abcdefghijklmnopqrstuvwxyz"
	charsetAlphaUpper = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	charsetDigits     = "0123456789"
	charsetHexLower   = "0123456789abcdef"
)

var builtinVariables = []builtinVariable{
	{
		spec: BuiltinVariableSpec{
			Name:        "ek_datetime",
			Label:       "Datetime",
			Syntax:      "{{ ek_datetime.dd-mm-yyyy }}",
			Description: "Current local date or time with custom format, preset, offset, or timezone.",
			Notes: []string{
				"Presets: iso, date, time, datetime, file, unix, unix_ms, year, month, day, hour, minute, second, weekday.",
				"Tokens: yyyy, yy, MMMM, MMM, MM, mm, dddd, ddd, dd, d, HH, hh, ss, SSS, A, a, Z, ZZ. Lowercase mm resolves to month or minute from context.",
			},
			Examples: []BuiltinVariableExample{
				{Syntax: "{{ ek_datetime }}", Description: "Default ISO 8601 timestamp", Example: "2026-12-18T05:16:13+07:00"},
				{Syntax: "{{ ek_datetime.dd-mm-yyyy }}", Description: "Custom date format", Example: "18-12-2026"},
				{Syntax: "{{ ek_datetime.yyyy-mm-dd }}", Description: "ISO date format", Example: "2026-12-18"},
				{Syntax: "{{ ek_datetime.HH:mm:ss }}", Description: "24-hour time", Example: "05:16:13"},
				{Syntax: "{{ ek_datetime.dd-mm-yyyy HH:mm }}", Description: "Combined date and time", Example: "18-12-2026 05:16"},
				{Syntax: "{{ ek_datetime.file }}", Description: "Filename-safe timestamp without colons", Example: "2026-12-18_05-16-13"},
				{Syntax: "{{ ek_datetime.unix }}", Description: "Unix timestamp in seconds", Example: "1797545773"},
				{Syntax: "{{ ek_datetime.weekday }}", Description: "Day of the week", Example: "Friday"},
				{Syntax: "{{ ek_datetime.+7d.dd-mm-yyyy }}", Description: "Date/time offset (+7d, -1d, +1w, +1M, -1y, +2h, -30m, +15s)", Example: "25-12-2026"},
				{Syntax: "{{ ek_datetime.HH:mm@UTC }}", Description: "Convert timezone (@UTC, @Asia/Jakarta, @+07:00)", Example: "22:16"},
			},
		},
		resolve: resolveDatetimeBuiltin,
	},
	{
		spec: BuiltinVariableSpec{
			Name:        "ek_random",
			Label:       "Random",
			Syntax:      "{{ ek_random.8 }}",
			Description: "Generates a random string, digits, range, hex, boolean, or pick from a list.",
			Notes: []string{
				"Length arguments support 1 to 256 characters. Bare {{ ek_random }} defaults to 8 lowercase alphanumeric characters.",
				"Repeated placeholders in the same template generate independent random values.",
			},
			Examples: []BuiltinVariableExample{
				{Syntax: "{{ ek_random.8 }}", Description: "Lowercase letters and digits of given length", Example: "k7m2p9x4"},
				{Syntax: "{{ ek_random.1-100 }}", Description: "Random integer between min and max (inclusive)", Example: "73"},
				{Syntax: "{{ ek_random.number.6 }}", Description: "Fixed-length digits with leading zeros kept", Example: "048291"},
				{Syntax: "{{ ek_random.hex.16 }}", Description: "Lowercase hexadecimal string", Example: "9f3a1c04b8e27d51"},
				{Syntax: "{{ ek_random.string.12 }}", Description: "Mixed-case letters and digits", Example: "aB9kZ2mQ4xL1"},
				{Syntax: "{{ ek_random.alpha.8 }}", Description: "Letters only (also supports lower.8 and upper.8)", Example: "kQmPxZbA"},
				{Syntax: "{{ ek_random.bool }}", Description: "Random boolean value", Example: "true"},
				{Syntax: "{{ ek_random.pick.a,b,c }}", Description: "Picks one random item from a comma-separated list", Example: "b"},
			},
		},
		resolve: resolveRandomBuiltin,
	},
}

// BuiltinVariableSpecs returns metadata for all registered built-in template variables.
func BuiltinVariableSpecs() []BuiltinVariableSpec {
	specs := make([]BuiltinVariableSpec, len(builtinVariables))
	for i, v := range builtinVariables {
		specs[i] = v.spec
	}
	return specs
}

// ResolveBuiltinTemplate resolves an ek_* template expression (without surrounding {{ }}).
// Returns ("", false) when the expression is not a valid built-in variable.
func ResolveBuiltinTemplate(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	if !strings.HasPrefix(expr, "ek_") {
		return "", false
	}

	name, arg, hasDot := strings.Cut(expr, ".")
	if hasDot && arg == "" {
		return "", false
	}

	for _, v := range builtinVariables {
		if v.spec.Name == name {
			return v.resolve(arg, hasDot)
		}
	}
	return "", false
}

func resolveDatetimeBuiltin(arg string, hasArg bool) (string, bool) {
	now := nowFunc()
	if !hasArg {
		return now.Format(time.RFC3339), true
	}

	spec := strings.TrimSpace(arg)
	if spec == "" {
		return "", false
	}

	// Optional timezone suffix: @UTC, @Local, @Asia/Jakarta, @+07:00, @-05:00
	if idx := strings.LastIndex(spec, "@"); idx != -1 {
		tzName := strings.TrimSpace(spec[idx+1:])
		loc, ok := parseTimezone(tzName)
		if !ok {
			return "", false
		}
		now = now.In(loc)
		spec = strings.TrimSpace(spec[:idx])
	}

	// Optional leading date/time offset: +7d.dd-mm-yyyy, -1M.yyyy-mm, +2h.HH:mm, +7d
	if strings.HasPrefix(spec, "+") || strings.HasPrefix(spec, "-") {
		offsetPart, rest, hasRest := strings.Cut(spec, ".")
		shifted, ok := applyDatetimeOffset(now, offsetPart)
		if !ok {
			return "", false
		}
		if hasRest && strings.TrimSpace(rest) == "" {
			return "", false
		}
		now = shifted
		spec = strings.TrimSpace(rest)
	}

	if spec == "" {
		return now.Format(time.RFC3339), true
	}

	if val, ok := formatDatetimePreset(now, spec); ok {
		return val, true
	}

	return formatDatetimeCustom(now, spec)
}

func parseTimezone(tz string) (*time.Location, bool) {
	if tz == "" {
		return nil, false
	}

	switch strings.ToLower(tz) {
	case "utc", "z":
		return time.UTC, true
	case "local":
		return time.Local, true
	}

	if tz[0] == '+' || tz[0] == '-' {
		return parseFixedTimezoneOffset(tz)
	}

	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, false
	}
	return loc, true
}

func parseFixedTimezoneOffset(tz string) (*time.Location, bool) {
	sign := 1
	signChar := '+'
	if tz[0] == '-' {
		sign = -1
		signChar = '-'
	}
	rest := tz[1:]
	if rest == "" {
		return nil, false
	}

	var hours, mins int
	var err error
	if hStr, mStr, hasColon := strings.Cut(rest, ":"); hasColon {
		if len(hStr) == 0 || len(hStr) > 2 || len(mStr) != 2 {
			return nil, false
		}
		hours, err = strconv.Atoi(hStr)
		if err != nil {
			return nil, false
		}
		mins, err = strconv.Atoi(mStr)
		if err != nil {
			return nil, false
		}
	} else {
		switch len(rest) {
		case 1, 2:
			hours, err = strconv.Atoi(rest)
			if err != nil {
				return nil, false
			}
		case 4:
			hours, err = strconv.Atoi(rest[:2])
			if err != nil {
				return nil, false
			}
			mins, err = strconv.Atoi(rest[2:])
			if err != nil {
				return nil, false
			}
		default:
			return nil, false
		}
	}

	if hours < 0 || hours > 14 || mins < 0 || mins >= 60 {
		return nil, false
	}
	if hours == 14 && mins > 0 {
		return nil, false
	}

	offsetSec := sign * (hours*3600 + mins*60)
	name := fmt.Sprintf("UTC%c%02d:%02d", signChar, hours, mins)
	return time.FixedZone(name, offsetSec), true
}

func applyDatetimeOffset(t time.Time, expr string) (time.Time, bool) {
	if len(expr) < 3 {
		return t, false
	}
	sign := 1
	switch expr[0] {
	case '+':
		sign = 1
	case '-':
		sign = -1
	default:
		return t, false
	}

	i := 1
	n := len(expr)
	parsedAny := false

	for i < n {
		numStart := i
		for i < n && expr[i] >= '0' && expr[i] <= '9' {
			i++
		}
		if i == numStart || i >= n {
			return t, false
		}
		val, err := strconv.Atoi(expr[numStart:i])
		if err != nil {
			return t, false
		}
		unit := expr[i]
		i++

		delta := sign * val
		switch unit {
		case 'y':
			t = t.AddDate(delta, 0, 0)
		case 'M':
			t = t.AddDate(0, delta, 0)
		case 'w':
			t = t.AddDate(0, 0, delta*7)
		case 'd':
			t = t.AddDate(0, 0, delta)
		case 'h':
			t = t.Add(time.Duration(delta) * time.Hour)
		case 'm':
			t = t.Add(time.Duration(delta) * time.Minute)
		case 's':
			t = t.Add(time.Duration(delta) * time.Second)
		default:
			return t, false
		}
		parsedAny = true
	}

	return t, parsedAny
}

func formatDatetimePreset(t time.Time, preset string) (string, bool) {
	switch strings.ToLower(preset) {
	case "iso":
		return t.Format(time.RFC3339), true
	case "date":
		return t.Format("2006-01-02"), true
	case "time":
		return t.Format("15:04:05"), true
	case "datetime":
		return t.Format("2006-01-02 15:04:05"), true
	case "file":
		return t.Format("2006-01-02_15-04-05"), true
	case "unix":
		return strconv.FormatInt(t.Unix(), 10), true
	case "unix_ms":
		return strconv.FormatInt(t.UnixMilli(), 10), true
	case "year":
		return fmt.Sprintf("%04d", t.Year()), true
	case "month":
		return t.Format("01"), true
	case "day":
		return t.Format("02"), true
	case "hour":
		return t.Format("15"), true
	case "minute":
		return t.Format("04"), true
	case "second":
		return t.Format("05"), true
	case "weekday":
		return t.Format("Monday"), true
	default:
		return "", false
	}
}

type dtTokenKind int

const (
	dtLiteral dtTokenKind = iota
	dtYear4
	dtYear2
	dtMonthFull
	dtMonthShort
	dtMonth2
	dtMonth1
	dtWeekdayFull
	dtWeekdayShort
	dtDay2
	dtDay1
	dtHour24_2
	dtHour24_1
	dtHour12_2
	dtHour12_1
	dtAmbiguousM2 // "mm" -> month or minute depending on context
	dtAmbiguousM1 // "m"  -> month or minute depending on context
	dtSecond2
	dtSecond1
	dtMillis3
	dtAMPMUpper
	dtAMPMLower
	dtTZColon
	dtTZCompact
)

type dtToken struct {
	kind dtTokenKind
	text string
}

type dtTokenRule struct {
	prefix string
	kind   dtTokenKind
}

var dtTokenRules = []dtTokenRule{
	{"YYYY", dtYear4},
	{"yyyy", dtYear4},
	{"MMMM", dtMonthFull},
	{"dddd", dtWeekdayFull},
	{"MMM", dtMonthShort},
	{"ddd", dtWeekdayShort},
	{"SSS", dtMillis3},
	{"YY", dtYear2},
	{"yy", dtYear2},
	{"MM", dtMonth2},
	{"DD", dtDay2},
	{"dd", dtDay2},
	{"HH", dtHour24_2},
	{"hh", dtHour12_2},
	{"mm", dtAmbiguousM2},
	{"ss", dtSecond2},
	{"ZZ", dtTZCompact},
	{"M", dtMonth1},
	{"D", dtDay1},
	{"d", dtDay1},
	{"H", dtHour24_1},
	{"h", dtHour12_1},
	{"m", dtAmbiguousM1},
	{"s", dtSecond1},
	{"A", dtAMPMUpper},
	{"a", dtAMPMLower},
	{"Z", dtTZColon},
}

func (k dtTokenKind) isDate() bool {
	switch k {
	case dtYear4, dtYear2, dtMonthFull, dtMonthShort, dtMonth2, dtMonth1, dtWeekdayFull, dtWeekdayShort, dtDay2, dtDay1:
		return true
	default:
		return false
	}
}

func (k dtTokenKind) isTime() bool {
	switch k {
	case dtHour24_2, dtHour24_1, dtHour12_2, dtHour12_1, dtSecond2, dtSecond1, dtMillis3, dtAMPMUpper, dtAMPMLower:
		return true
	default:
		return false
	}
}

func formatDatetimeCustom(t time.Time, pattern string) (string, bool) {
	tokens, ok := tokenizeDatetimePattern(pattern)
	if !ok {
		return "", false
	}

	var b strings.Builder
	for i, tok := range tokens {
		switch tok.kind {
		case dtLiteral:
			b.WriteString(tok.text)
		case dtYear4:
			b.WriteString(fmt.Sprintf("%04d", t.Year()))
		case dtYear2:
			b.WriteString(t.Format("06"))
		case dtMonthFull:
			b.WriteString(t.Format("January"))
		case dtMonthShort:
			b.WriteString(t.Format("Jan"))
		case dtMonth2:
			b.WriteString(t.Format("01"))
		case dtMonth1:
			b.WriteString(strconv.Itoa(int(t.Month())))
		case dtWeekdayFull:
			b.WriteString(t.Format("Monday"))
		case dtWeekdayShort:
			b.WriteString(t.Format("Mon"))
		case dtDay2:
			b.WriteString(t.Format("02"))
		case dtDay1:
			b.WriteString(strconv.Itoa(t.Day()))
		case dtHour24_2:
			b.WriteString(t.Format("15"))
		case dtHour24_1:
			b.WriteString(strconv.Itoa(t.Hour()))
		case dtHour12_2:
			b.WriteString(t.Format("03"))
		case dtHour12_1:
			b.WriteString(t.Format("3"))
		case dtAmbiguousM2:
			if isMonthContext(tokens, i) {
				b.WriteString(t.Format("01"))
			} else {
				b.WriteString(t.Format("04"))
			}
		case dtAmbiguousM1:
			if isMonthContext(tokens, i) {
				b.WriteString(strconv.Itoa(int(t.Month())))
			} else {
				b.WriteString(strconv.Itoa(t.Minute()))
			}
		case dtSecond2:
			b.WriteString(t.Format("05"))
		case dtSecond1:
			b.WriteString(strconv.Itoa(t.Second()))
		case dtMillis3:
			b.WriteString(fmt.Sprintf("%03d", t.Nanosecond()/1e6))
		case dtAMPMUpper:
			b.WriteString(t.Format("PM"))
		case dtAMPMLower:
			b.WriteString(t.Format("pm"))
		case dtTZColon:
			b.WriteString(t.Format("Z07:00"))
		case dtTZCompact:
			b.WriteString(t.Format("-0700"))
		}
	}

	return b.String(), true
}

func tokenizeDatetimePattern(pattern string) ([]dtToken, bool) {
	var tokens []dtToken
	hasDatetimeToken := false

	i := 0
	n := len(pattern)
	for i < n {
		ch := pattern[i]

		// Escaped literal in brackets [...] or single quotes '...'
		if ch == '[' || ch == '\'' {
			closing := byte(']')
			if ch == '\'' {
				closing = '\''
			}
			end := strings.IndexByte(pattern[i+1:], closing)
			if end == -1 {
				return nil, false
			}
			tokens = append(tokens, dtToken{kind: dtLiteral, text: pattern[i+1 : i+1+end]})
			i = i + 1 + end + 1
			continue
		}

		// ASCII alphabetic characters must decompose cleanly into known tokens (or ISO 'T' separator).
		if isASCIILetter(ch) {
			matched := false
			for _, rule := range dtTokenRules {
				if strings.HasPrefix(pattern[i:], rule.prefix) {
					tokens = append(tokens, dtToken{kind: rule.kind, text: rule.prefix})
					hasDatetimeToken = true
					i += len(rule.prefix)
					matched = true
					break
				}
			}
			if !matched {
				if ch == 'T' {
					tokens = append(tokens, dtToken{kind: dtLiteral, text: "T"})
					i++
					continue
				}
				return nil, false
			}
			continue
		}

		// Non-letter separator or punctuation literal (e.g. -, /, :, _, ., space)
		start := i
		for i < n && !isASCIILetter(pattern[i]) && pattern[i] != '[' && pattern[i] != '\'' {
			i++
		}
		tokens = append(tokens, dtToken{kind: dtLiteral, text: pattern[start:i]})
	}

	if !hasDatetimeToken {
		return nil, false
	}
	return tokens, true
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// isMonthContext resolves whether an ambiguous "mm" or "m" token at index idx
// represents month (true) or minute (false) using surrounding date/time tokens.
func isMonthContext(tokens []dtToken, idx int) bool {
	prevKind, prevHasSpace := neighborToken(tokens, idx, -1)
	nextKind, nextHasSpace := neighborToken(tokens, idx, 1)

	// Tightly coupled time neighbor (no whitespace, e.g. HH:mm, HH-mm, mm:ss, HHmmss) -> minute
	if (prevKind.isTime() && !prevHasSpace) || (nextKind.isTime() && !nextHasSpace) {
		return false
	}
	// Tightly coupled date neighbor (no whitespace, e.g. dd-mm-yyyy, yyyy-mm, yyyymmdd) -> month
	if (prevKind.isDate() && !prevHasSpace) || (nextKind.isDate() && !nextHasSpace) {
		return true
	}

	// Space-separated neighbors (e.g. "dd mm yyyy" vs "HH mm ss")
	if prevKind.isTime() || nextKind.isTime() {
		return false
	}
	if prevKind.isDate() || nextKind.isDate() {
		return true
	}

	// Standalone mm / m defaults to minute (use "MM" or preset "month" for standalone month).
	return false
}

func neighborToken(tokens []dtToken, idx int, dir int) (dtTokenKind, bool) {
	hasBoundary := false
	for j := idx + dir; j >= 0 && j < len(tokens); j += dir {
		if tokens[j].kind == dtLiteral {
			if tokens[j].text == "T" || strings.ContainsFunc(tokens[j].text, unicode.IsSpace) {
				hasBoundary = true
			}
			continue
		}
		return tokens[j].kind, hasBoundary
	}
	return dtLiteral, hasBoundary
}

func resolveRandomBuiltin(arg string, hasArg bool) (string, bool) {
	if !hasArg {
		return randomFromCharset(charsetAlnumLower, defaultRandomLength)
	}

	spec := strings.TrimSpace(arg)
	if spec == "" {
		return "", false
	}

	// Shorthand: {{ ek_random.8 }} -> lowercase alphanumeric of given length
	if length, ok := parseRandomLength(spec); ok {
		return randomFromCharset(charsetAlnumLower, length)
	}

	// Shorthand range: {{ ek_random.1-100 }} -> inclusive integer in [min, max]
	if minVal, maxVal, ok := parseRandomRange(spec); ok {
		return randomIntInRange(minVal, maxVal)
	}

	mode, rest, hasRest := strings.Cut(spec, ".")
	if hasRest && strings.TrimSpace(rest) == "" {
		return "", false
	}

	switch strings.ToLower(mode) {
	case "alnum":
		length, ok := resolveLengthArg(rest, hasRest, defaultRandomLength)
		if !ok {
			return "", false
		}
		return randomFromCharset(charsetAlnumLower, length)
	case "string":
		length, ok := resolveLengthArg(rest, hasRest, defaultRandomLength)
		if !ok {
			return "", false
		}
		return randomFromCharset(charsetAlnumMixed, length)
	case "alpha":
		length, ok := resolveLengthArg(rest, hasRest, defaultRandomLength)
		if !ok {
			return "", false
		}
		return randomFromCharset(charsetAlphaMixed, length)
	case "lower":
		length, ok := resolveLengthArg(rest, hasRest, defaultRandomLength)
		if !ok {
			return "", false
		}
		return randomFromCharset(charsetAlphaLower, length)
	case "upper":
		length, ok := resolveLengthArg(rest, hasRest, defaultRandomLength)
		if !ok {
			return "", false
		}
		return randomFromCharset(charsetAlphaUpper, length)
	case "number", "digits":
		length, ok := resolveLengthArg(rest, hasRest, defaultRandomNumberLen)
		if !ok {
			return "", false
		}
		return randomFromCharset(charsetDigits, length)
	case "hex":
		length, ok := resolveLengthArg(rest, hasRest, defaultRandomHexLen)
		if !ok {
			return "", false
		}
		return randomFromCharset(charsetHexLower, length)
	case "int":
		if !hasRest {
			return "", false
		}
		minVal, maxVal, ok := parseRandomRange(strings.TrimSpace(rest))
		if !ok {
			return "", false
		}
		return randomIntInRange(minVal, maxVal)
	case "bool":
		if hasRest {
			return "", false
		}
		n, ok := randomInt64(2)
		if !ok {
			return "", false
		}
		if n == 0 {
			return "false", true
		}
		return "true", true
	case "pick":
		if !hasRest {
			return "", false
		}
		items := strings.Split(rest, ",")
		if len(items) == 0 {
			return "", false
		}
		idx, ok := randomInt64(int64(len(items)))
		if !ok {
			return "", false
		}
		return items[idx], true
	default:
		return "", false
	}
}

func resolveLengthArg(rest string, hasRest bool, defaultLen int) (int, bool) {
	if !hasRest {
		return defaultLen, true
	}
	return parseRandomLength(strings.TrimSpace(rest))
}

func parseRandomLength(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > maxRandomLength {
		return 0, false
	}
	return n, true
}

func parseRandomRange(s string) (int64, int64, bool) {
	left, right, ok := strings.Cut(s, "-")
	if !ok || left == "" || right == "" {
		return 0, 0, false
	}
	for i := 0; i < len(left); i++ {
		if left[i] < '0' || left[i] > '9' {
			return 0, 0, false
		}
	}
	for i := 0; i < len(right); i++ {
		if right[i] < '0' || right[i] > '9' {
			return 0, 0, false
		}
	}
	minVal, err := strconv.ParseInt(left, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	maxVal, err := strconv.ParseInt(right, 10, 64)
	if err != nil || maxVal < minVal {
		return 0, 0, false
	}
	return minVal, maxVal, true
}

func randomIntInRange(minVal, maxVal int64) (string, bool) {
	if minVal == maxVal {
		return strconv.FormatInt(minVal, 10), true
	}
	// Use big.Int to avoid uint64/int64 overflow on large spans.
	span := new(big.Int).Sub(big.NewInt(maxVal), big.NewInt(minVal))
	span.Add(span, big.NewInt(1))
	offset, err := crand.Int(randReader, span)
	if err != nil {
		return "", false
	}
	res := new(big.Int).Add(big.NewInt(minVal), offset)
	return res.String(), true
}

func randomInt64(maxExclusive int64) (int64, bool) {
	if maxExclusive <= 0 {
		return 0, false
	}
	n, err := crand.Int(randReader, big.NewInt(maxExclusive))
	if err != nil {
		return 0, false
	}
	return n.Int64(), true
}

func randomFromCharset(charset string, length int) (string, bool) {
	if length < 1 || length > maxRandomLength || len(charset) == 0 {
		return "", false
	}
	max := big.NewInt(int64(len(charset)))
	out := make([]byte, length)
	for i := 0; i < length; i++ {
		idx, err := crand.Int(randReader, max)
		if err != nil {
			return "", false
		}
		out[i] = charset[idx.Int64()]
	}
	return string(out), true
}
