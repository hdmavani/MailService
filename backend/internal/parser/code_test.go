package parser

import "testing"

func TestFindCode(t *testing.T) {
	cases := []struct {
		name, subject, text, want string
	}{
		{"subject first", "482913 is your verification code", "", "482913"},
		{"after keyword", "Sign in to Example", "Your verification code is: 731 204. It expires in 10 minutes.", "731204"},
		{"label colon", "Your login", "Code: 5521", "5521"},
		{"letters and digits", "Confirm your email", "Enter this code: K7Q2ZP", "K7Q2ZP"},
		{"OTP", "", "Use OTP 09123877 to finish signing in.", "09123877"},
		{"chinese", "", "您的验证码是 667788，5分钟内有效。", "667788"},
		{"no keyword", "Order shipped", "Your order 12345678 is on its way.", ""},
		{"price", "Invoice", "Your code for the discount saves $1500 today", ""},
		{"year", "", "Code of conduct updated in 2025", ""},
		{"capital words", "", "YOUR CODE IS BELOW", ""},
		{"link", "", "Verify at https://example.com/verify/123456", ""},
		{"order number", "", "Your code applies to order #445566", ""},
		{"pinned is not pin", "", "We pinned 123456 messages", ""},
	}
	for _, c := range cases {
		if got := FindCode(c.subject, c.text); got != c.want {
			t.Errorf("%s: FindCode(%q, %q) = %q, want %q", c.name, c.subject, c.text, got, c.want)
		}
	}
}
