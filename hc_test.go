package main

import "testing"

func TestParseHCList(t *testing.T) {
	out := []byte(`{"hidden_finished":0,"terminals":[
		{"address":"t1q","name":"shop-fc1","state":"live","status":"working","cwd":"/src/shop"},
		{"address":"t21","name":"win.dows","state":"live","status":"idle","cwd":"/src/w"},
		{"address":"t30","state":"live","status":"blocked"},
		{"address":"t9","name":"old","state":"finished","status":"done"}]}`)
	got := parseHCList(out)
	if len(got) != 3 {
		t.Fatalf("finished terminals should be dropped, got %d", len(got))
	}
	names := []string{viewName(got[0]), viewName(got[1]), viewName(got[2])}
	want := []string{"shop-fc1", "win_dows", "t30"}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("view name %d: got %q, want %q", i, names[i], want[i])
		}
	}
	if parseHCList([]byte("not json")) != nil {
		t.Error("bad output should give no terminals")
	}
}
