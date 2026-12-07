package steps

import (
	"reflect"
	"strings"
	"testing"
)

func TestWrap(t *testing.T) {
	cases := []struct {
		goos, self string
		c          Cmd
		want       string
	}{
		{"linux", "root", Cmd{Name: "apt-get", Args: []string{"update"}}, "apt-get update"},
		{"linux", "root", Cmd{Name: "mise", Args: []string{"ls"}, AsUser: true}, "runuser -u ada -- sh -c " + UserShell + " _ mise ls"},
		{"linux", "root", Cmd{Name: "cat", As: "mcp-ada"}, "runuser -u mcp-ada -- cat"},
		{"darwin", "ada", Cmd{Name: "mise", Args: []string{"ls"}, AsUser: true}, "sh -c " + UserShell + " _ mise ls"},
		{"darwin", "ada", Cmd{Name: "cat", As: "nobody"}, "sudo -n -u nobody -- cat"},
		{"darwin", "ada", Cmd{Name: "launchctl", Args: []string{"list"}}, "sudo -n -- launchctl list"},
	}
	for _, tc := range cases {
		if got := strings.Join(wrap(tc.goos, tc.self, "ada", tc.c), " "); got != tc.want {
			t.Errorf("%s as %s, %+v:\n got %q\nwant %q", tc.goos, tc.self, tc.c, got, tc.want)
		}
	}
	if got := asUser("darwin", "ada", "ada", []string{"true"}); !reflect.DeepEqual(got, []string{"true"}) {
		t.Errorf("asUser self = %v", got)
	}
}
