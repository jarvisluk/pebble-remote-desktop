package bridge

import (
	"os"
	"testing"

	"github.com/jarvisluk/pebble-remote-desktop/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.ScrubHostEnv()
	os.Exit(m.Run())
}
