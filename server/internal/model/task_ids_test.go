package model

import (
	"slices"
	"testing"
)

func TestParseTaskIDsRetainsOrder(t *testing.T) {
	if len(ParseTaskIDs("  ")) != 0 || !slices.Equal(ParseTaskIDs("2, 3 , -1,2,,bad,4294967296,1"), []uint{2, 3, 1}) {
		t.Fatal("unexpected stored task references")
	}
}
