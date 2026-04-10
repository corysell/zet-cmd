package fs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/muxit-studio/test/assert"
)

func TestGrep(t *testing.T) {
	t.Run("can grep recursively through directories", func(t *testing.T) {
		base := filepath.Join(os.TempDir(), "zet_test_grep")
		t.Cleanup(func() {
			os.RemoveAll(base)
		})

		Mkdir(base)

		f := filepath.Join(base, "file.txt")
		Write(f, "some text\nanother text\n")

		results, _ := Grep("another text", []string{base}, []*Result{})
		assert.Equal(t, len(results), 1, "len(result) should be 1")
		assert.Equal(t, results[0].Path, f, "first result path should match")
		assert.Equal(t, results[0].LineNr, 2, "first result must be on line 2")

		sub1 := filepath.Join(base, "1")
		sub2 := filepath.Join(base, "1", "2")
		sub3 := filepath.Join(base, "1", "2", "3")
		Mkdir(sub1)
		Mkdir(sub2)
		Mkdir(sub3)

		Write(f, "some text\nanother text\nsome text\n")
		Write(filepath.Join(sub1, "file.txt"), "some text\n")
		Write(filepath.Join(sub2, "file.txt"), "some text\n")
		Write(filepath.Join(sub3, "file.txt"), "some text\n")

		results, _ = Grep("some text", []string{base}, []*Result{})
		assert.Equal(t, len(results), 5, "len(result) should be 5")

		Write(filepath.Join(base, "file1.txt"), "key text\n")

		results, _ = Grep("text", []string{base}, []*Result{})
		assert.Equal(t, len(results), 7, "len(result) should be 7")
	})
}
