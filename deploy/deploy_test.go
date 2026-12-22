package deploy

import (
	"io/fs"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type composeFile struct {
	Services map[string]struct {
		Ports []any  `yaml:"ports"`
		Image string `yaml:"image"`
		Build any    `yaml:"build"`
	} `yaml:"services"`
}

func loadCompose(t *testing.T) composeFile {
	t.Helper()
	data, err := fs.ReadFile(Files, "compose/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c composeFile
	if err := yaml.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Services) == 0 {
		t.Fatal("no services")
	}
	return c
}

// TestPortsBindToLoopbackOnly: nothing in the stack may listen on a public interface.
func TestPortsBindToLoopbackOnly(t *testing.T) {
	for name, svc := range loadCompose(t).Services {
		for _, p := range svc.Ports {
			s, ok := p.(string)
			if !ok {
				t.Errorf("%s: use the short port syntax so it can be checked: %v", name, p)
				continue
			}
			if !strings.HasPrefix(s, "127.0.0.1:") || strings.Count(s, ":") != 2 {
				t.Errorf("%s: port %q must be published as 127.0.0.1:<host>:<container>", name, s)
			}
		}
	}
}

// TestImagesArePinned: every Dockerfile starts from an exact version.
func TestImagesArePinned(t *testing.T) {
	err := fs.WalkDir(Files, "compose", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != "Dockerfile" {
			return err
		}
		data, err := fs.ReadFile(Files, path)
		if err != nil {
			return err
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 || f[0] != "FROM" {
				continue
			}
			img := f[1]
			if !strings.Contains(img, ":") || strings.HasSuffix(img, ":latest") {
				t.Errorf("%s: image %q is not pinned to a version", path, img)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
