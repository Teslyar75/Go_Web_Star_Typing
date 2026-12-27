package term

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDockerSimRunAndPersist(t *testing.T) {
	d := NewDockerSim()
	out, code := d.Execute("docker run -d -p 9000:9000 --name my_orion ship/orion")
	if code != 0 || !strings.Contains(out, "\n") {
		t.Fatalf("run: code=%d out=%q", code, out)
	}
	b, err := json.Marshal(d.ToMap())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	d2 := FromMap(m)
	if len(d2.Containers) != 1 {
		t.Fatalf("containers %d", len(d2.Containers))
	}
}
