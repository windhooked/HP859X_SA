package analyzer

import "testing"

func TestCheckCommands(t *testing.T) {
	for _, msg := range []string{
		"CAL INIT;", "CAL STORE;", "CAL FETCH;", "FACTSET;", "INIT FLAT;", "CF -37HZ;", "CF 1HZ;CAL INIT;",
		"CF?", "", ";", "ID?;;", "TRA 1;", "AT 5DB;", "AT -10DB;", "RL 1E3DM;", "CF 1HZ\nCAL INIT;", "cf?;",
	} {
		if checkCommands(msg) == nil {
			t.Errorf("%q would be sent", msg)
		}
	}
	for _, msg := range []string{"ID?;", "TS;", "AT 0DB;", "AT 70DB;", "TDF A;MDS W;TRA?;", setup} {
		if err := checkCommands(msg); err != nil {
			t.Error(err)
		}
	}
}
