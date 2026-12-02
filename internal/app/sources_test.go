package app

import "testing"

func TestParseDomains(t *testing.T) {
	values := parseDomains(`
# comment
server=/example.com/223.5.5.5
||blocked.example^
*.wild.example
0.0.0.0 ads.example
1.2.3.4
`)
	for _, want := range []string{"example.com", "blocked.example", "wild.example", "ads.example"} {
		found := false
		for _, value := range values {
			if value == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %s in %v", want, values)
		}
	}
}

func TestParseCIDRs(t *testing.T) {
	values := parseCIDRs("1.2.3.0/24\n2001:db8::/32\ninvalid\n8.8.8.8")
	if len(values) != 2 {
		t.Fatalf("unexpected values: %v", values)
	}
}
