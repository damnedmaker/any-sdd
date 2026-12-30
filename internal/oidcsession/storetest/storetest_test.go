package storetest_test

import (
	"testing"

	"github.com/damnedmaker/any-sdd/internal/oidcsession"
	"github.com/damnedmaker/any-sdd/internal/oidcsession/storetest"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) oidcsession.Store { return storetest.NewMemory() })
}
