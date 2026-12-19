package security

import (
	"strings"
	"testing"
)

func TestValidateNewPasswordMeasuresCharactersAndEncodedBytes(t *testing.T) {
	for _, invalid := range []string{"", "        ", "1234567", "三个字", strings.Repeat("字", 25), strings.Repeat("a", 73), string([]byte{0xff}) + "abcdefgh"} {
		if err := ValidateNewPassword(invalid); err == nil {
			t.Errorf("accepted invalid password (%d bytes)", len(invalid))
		}
	}
	for _, valid := range []string{"a bcdef ", strings.Repeat("字", 24), strings.Repeat("a", 72), "数据库恢复演练专用"} {
		if err := ValidateNewPassword(valid); err != nil {
			t.Errorf("rejected valid password (%d bytes): %v", len(valid), err)
		}
	}
}
