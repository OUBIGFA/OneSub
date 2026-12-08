package transcribe

import (
	"os"
	"testing"
)

func TestLibraryContract(t *testing.T) {
	dir := os.Getenv("ONESUB_TRANSCRIBE_TEST_RUNTIME")
	if dir == "" {
		t.Skip("set ONESUB_TRANSCRIBE_TEST_RUNTIME to test the pinned binary")
	}
	api, err := loadLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer api.close()
	if err := api.checkABI(); err != nil {
		t.Fatal(err)
	}
}
