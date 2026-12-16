package rollout

import "testing"

func TestRole(t *testing.T) {
	for _, tc := range []struct {
		role   Role
		expect bool
	}{{Standalone, true}, {Bridge, false}, {Primary, true}} {
		t.Setenv(Env, string(tc.role))
		if err := Current().Validate(); err != nil {
			t.Fatal(err)
		}
		ran := false
		StartJob(func() { ran = true })
		if ran != tc.expect {
			t.Fatalf("role %q started job = %v", tc.role, ran)
		}
	}
	if Role("primray").Validate() == nil {
		t.Error("invalid role must fail startup")
	}
}
