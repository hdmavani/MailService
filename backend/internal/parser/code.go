package parser

import (
	"io"
	"regexp"
	"strings"
	"unicode"
)

// Words that come right before or after a sign-in or verification code. A
// message that has none of them has no code: a number on its own (an order,
// a price, a phone number) is never taken for one.
var codeKeywords = []string{
	"verification code", "verification", "verify", "security code", "login code",
	"sign-in code", "sign in code", "signin code", "one-time", "one time", "otp",
	"passcode", "pass code", "auth code", "authentication code", "2fa", "two-factor",
	"confirmation code", "access code", "pin", "code",
	// Other languages cloud-style mail often arrives in
	"验证码", "校验码", "驗證碼", "確認コード", "認証コード", "código", "codigo",
	"bestätigungscode", "sicherheitscode", "code de vérification", "kod", "код",
}

// A code candidate: 4 to 8 digits (also written 123-456 or 123 456), or 4 to
// 8 capital letters and digits with at least one digit (A1B2C3)
var codeCandidate = regexp.MustCompile(`\b(\d{3,4}[- ]\d{3,4}|\d{4,8}|[A-Z0-9]{4,8})\b`)

// What can't be a code: links, addresses, and what follows a currency sign
// or a #
var (
	codeNoise  = regexp.MustCompile(`(?i)(https?://\S+|www\.\S+|\S+@\S+\.\S+)`)
	keywordGap = 120 // characters after a keyword a code may be
	gapBefore  = 40  // characters before ("123456 is your code")
)

// MaxCodeText is how much of a message's text FindCode looks at
const MaxCodeText = 8000

// FindCode returns the sign-in or verification code in a message, or "" when
// it doesn't look like it carries one. The subject is tried first ("123456 is
// your code"), then the start of the text. Only a candidate near a word such
// as "code", "verification" or "OTP" counts, and the closest one wins.
// Nothing here sends the message anywhere: it is plain text matching.
func FindCode(subject, text string) string {
	if c := codeIn(subject); c != "" {
		return c
	}
	if len(text) > MaxCodeText {
		text = text[:MaxCodeText]
	}
	return codeIn(text)
}

func codeIn(s string) string {
	if s == "" {
		return ""
	}
	s = codeNoise.ReplaceAllStringFunc(s, func(m string) string { return strings.Repeat(" ", len(m)) })
	lower := strings.ToLower(s)
	// ToLower can change byte lengths (rare letters); positions would drift
	if len(lower) != len(s) {
		return ""
	}
	var keywords [][2]int
	for _, k := range codeKeywords {
		for i := 0; ; {
			j := strings.Index(lower[i:], k)
			if j < 0 {
				break
			}
			j += i
			end := j + len(k)
			// A whole word for Latin keywords: "pin" is not "pinned" or "spin"
			if isWordByte(lower, j-1) || isWordByte(lower, end) {
				i = j + 1
				continue
			}
			keywords = append(keywords, [2]int{j, end})
			i = end
		}
	}
	if len(keywords) == 0 {
		return ""
	}

	best, bestDist := "", -1
	for _, m := range codeCandidate.FindAllStringIndex(s, -1) {
		raw := s[m[0]:m[1]]
		code, ok := codeValue(raw)
		if !ok || preceded(s, m[0]) {
			continue
		}
		for _, k := range keywords {
			// The keyword itself ("CODE") is not a code
			if m[0] < k[1] && m[1] > k[0] {
				continue
			}
			var dist int
			switch {
			case m[0] >= k[1] && m[0]-k[1] <= keywordGap:
				dist = m[0] - k[1]
			case m[1] <= k[0] && k[0]-m[1] <= gapBefore:
				dist = k[0] - m[1]
			default:
				continue
			}
			// Prefer digits: "Your CODE is 482913"
			if !isDigits(code) {
				dist += 30
			}
			if bestDist < 0 || dist < bestDist {
				best, bestDist = code, dist
			}
		}
	}
	return best
}

// codeValue checks a candidate and returns it without separators
func codeValue(raw string) (string, bool) {
	code := strings.NewReplacer("-", "", " ", "").Replace(raw)
	if len(code) < 4 || len(code) > 8 {
		return "", false
	}
	if isDigits(code) {
		// A year is not a code
		if len(code) == 4 && (strings.HasPrefix(code, "19") || strings.HasPrefix(code, "20")) {
			return "", false
		}
		return code, true
	}
	if raw != code {
		return "", false // separators only between digits
	}
	// Letters and digits: at least one of each, so words in capitals
	// ("HELLO") and plain numbers are told apart
	hasDigit, hasLetter := false, false
	for _, r := range code {
		if unicode.IsDigit(r) {
			hasDigit = true
		} else {
			hasLetter = true
		}
	}
	return code, hasDigit && hasLetter
}

// preceded reports a candidate that is part of something else: right after
// a decimal point, comma, slash or another digit group (a price, a date, a
// longer number), or after a currency sign or # (an amount, an order)
func preceded(s string, at int) bool {
	if at > 0 && strings.ContainsRune(".,/+-_", rune(s[at-1])) {
		return true
	}
	before := strings.TrimRight(s[max(0, at-6):at], " ")
	for _, sign := range []string{"$", "#", "€", "£", "¥", "₹", "no.", "No."} {
		if strings.HasSuffix(before, sign) {
			return true
		}
	}
	return false
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// isWordByte reports an ASCII letter or digit at i (false out of range)
func isWordByte(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return false
	}
	c := s[i]
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

// ArrivalText reads what filing and code detection look at in an arriving
// message: its text (HTML reduced to text), at most maxArrivalText
// characters. A message that can't be read has none.
func ArrivalText(r io.Reader) string {
	m, err := ReadText(r, maxArrivalText)
	if err != nil {
		return ""
	}
	return m.Text
}

const maxArrivalText = 100000
