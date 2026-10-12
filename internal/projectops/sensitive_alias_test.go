package projectops

import "testing"

func TestCustomSensitivePathsDenyCaseAliases(t *testing.T) {
	s, root, scope := testService(t, true, "Private/**", "Config/*.JSON", "Tokens.txt")
	put(t, root, "private/value.txt", "private")
	put(t, root, "config/setting.json", "private")
	put(t, root, "tokens.txt", "private")
	for _, name := range []string{"private/value.txt", "PRIVATE/value.txt", "config/setting.json", "CONFIG/SETTING.JSON", "tokens.txt", "TOKENS.txt"} {
		if _, err := s.Read(name, 0, 64); err == nil {
			t.Fatalf("sensitive read admitted alias %q", name)
		}
		if _, err := s.Write(name, "replacement", "", scope); err == nil {
			t.Fatalf("sensitive write admitted alias %q", name)
		}
		if _, err := s.ApplyPatch([]FileEdit{{Path: name, OldText: "private", NewText: "replacement"}}, false, scope); err == nil {
			t.Fatalf("sensitive patch admitted alias %q", name)
		}
	}
	for _, name := range []string{"private/value.txt", "config/setting.json", "tokens.txt"} {
		if got := content(t, root, name); got != "private" {
			t.Fatalf("sensitive file changed: %s", name)
		}
	}
}
