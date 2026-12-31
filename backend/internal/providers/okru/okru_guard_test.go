package okru

import "testing"

func TestOKRuVKIDActionURLAllowlist(t *testing.T) {
	base := "https://ok.ru"
	allowed := []string{
		"https://ok.ru/dk?cmd=AnonymLogin",
		"https://m.ok.ru/autologin",
		"https://vk.com/login.php",
		"https://id.vk.ru/autologin",
	}
	for _, raw := range allowed {
		if !isSafeURL(raw, base) {
			t.Errorf("isSafeURL(%q, %q) = false, want true", raw, base)
		}
	}
	blocked := []string{
		"https://evil.example/steal",
		"https://ok.ru.evil.example/steal",
		"http://127.0.0.1/autologin",
		"https://user:pass@ok.ru/autologin",
		"ftp://ok.ru/autologin",
		"https://evil.example/?next=https://ok.ru",
	}
	for _, raw := range blocked {
		if isSafeURL(raw, base) {
			t.Errorf("isSafeURL(%q, %q) = true, want false", raw, base)
		}
	}
	// A non-ok.ru configured base only accepts its own host (plus VK login domains).
	if !isSafeURL("https://mirror.example/login", "https://mirror.example") {
		t.Error("same-host action must be allowed for non-ok.ru base")
	}
	if isSafeURL("https://other.example/login", "https://mirror.example") {
		t.Error("foreign host action must be rejected")
	}
	// Local test bases keep accepting relative/loopback endpoints.
	if !isSafeURL("http://127.0.0.1:8080/autologin", "http://127.0.0.1:8080") {
		t.Error("local base loopback action must stay allowed")
	}
}
