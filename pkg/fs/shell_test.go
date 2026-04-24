package fs

import "testing"

func TestSplitCommand(t *testing.T) {
	t.Run("splits plain command", func(t *testing.T) {
		got, err := splitCommand("nvim -u NONE")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"nvim", "-u", "NONE"}
		assertTokensEqual(t, got, want)
	})

	t.Run("supports quoted executable path", func(t *testing.T) {
		got, err := splitCommand(`"C:\Program Files\Neovim\bin\nvim.exe" -u NORC`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{`C:\Program Files\Neovim\bin\nvim.exe`, "-u", "NORC"}
		assertTokensEqual(t, got, want)
	})

	t.Run("supports quoted args", func(t *testing.T) {
		got, err := splitCommand(`code --goto "C:\Users\Me\Notes\todo.md:12"`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"code", "--goto", `C:\Users\Me\Notes\todo.md:12`}
		assertTokensEqual(t, got, want)
	})

	t.Run("rejects unclosed quote", func(t *testing.T) {
		_, err := splitCommand(`"C:\Program Files\Neovim\bin\nvim.exe -u NORC`)
		if err == nil {
			t.Fatal("expected error for unclosed quote")
		}
	})
}

func assertTokensEqual(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len mismatch: got=%d want=%d values=%v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("token mismatch at %d: got=%q want=%q", i, got[i], want[i])
		}
	}
}
