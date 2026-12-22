package product

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConnectDefaultRuntimeDefinition_BuildDefaultRuntimeYAML(t *testing.T) {
	fullImg := &ConnectRuntimeImageDefinition{
		PyVersion:     "3.8.16",
		RVersion:      "3.6.3",
		OSVersion:     "ubuntu2204",
		QuartoVersion: "1.3.340",
		Repo:          "ghcr.io/rstudio/content-pro",
	}

	overrideImage := ConnectRuntimeImageDefinition{
		Repo:        "repo",
		TagOverride: "some-tag",
		RVersion:    "1.2.3",
	}

	t.Run("typical", func(t *testing.T) {
		r := require.New(t)

		full := &ConnectRuntimeDefinition{
			Images: []RuntimeYAMLImageEntry{fullImg.MustGenerateImageEntry()},
		}

		str, err := full.BuildDefaultRuntimeYAML()
		r.NoError(err)
		r.Contains(str, "name: Kubernetes")
		r.Contains(str, "name: ghcr.io/rstudio/content-pro:r3.6.3-py3.8.16-ubuntu2204")
		r.Contains(str, "python:")
	})

	t.Run("with override", func(t *testing.T) {
		r := require.New(t)

		override := ConnectRuntimeDefinition{
			Images: []RuntimeYAMLImageEntry{
				overrideImage.MustGenerateImageEntry(),
			},
		}

		str, err := override.BuildDefaultRuntimeYAML()
		r.NoError(err)
		r.Contains(str, "name: Kubernetes")
		r.Contains(str, "name: repo:some-tag")
		r.NotContains(str, "python:")
		r.Contains(str, "path: /opt/R/1.2.3/bin/R")
	})

	t.Run("multiple", func(t *testing.T) {
		r := require.New(t)

		double := ConnectRuntimeDefinition{
			Images: []RuntimeYAMLImageEntry{
				fullImg.MustGenerateImageEntry(),
				overrideImage.MustGenerateImageEntry(),
			},
		}

		str, err := double.BuildDefaultRuntimeYAML()
		r.NoError(err)
		r.Contains(str, "name: Kubernetes")
		r.Contains(str, "name: ghcr.io/rstudio/content-pro:r3.6.3-py3.8.16-ubuntu2204")
		r.Contains(str, "python:")
		r.Contains(str, "path: /opt/R/3.6.3/bin/R")
		r.Contains(str, "path: /opt/R/1.2.3/bin/R")
	})
}

func TestConnectRuntimeImageDefinition(t *testing.T) {
	t.Run("GenerateImageEntry", func(t *testing.T) {
		t.Run("valid", func(t *testing.T) {
			r := require.New(t)
			def := &ConnectRuntimeImageDefinition{
				PyVersion:     "3.8.16",
				RVersion:      "3.6.3",
				OSVersion:     "ubuntu2204",
				QuartoVersion: "1.3.340",
				Repo:          "ghcr.io/rstudio/content-pro",
			}

			img, err := def.GenerateImageEntry()
			r.NoError(err)
			r.NotNil(img)
		})

		t.Run("missing python", func(t *testing.T) {
			r := require.New(t)
			def := &ConnectRuntimeImageDefinition{
				RVersion:      "3.6.3",
				OSVersion:     "ubuntu2204",
				QuartoVersion: "1.3.340",
				Repo:          "ghcr.io/rstudio/content-pro",
			}
			_, err := def.GenerateImageEntry()
			r.Error(err)
			r.ErrorIs(err, InvalidConnectRuntimeImageDefinitionError)
		})

		t.Run("missing r", func(t *testing.T) {
			r := require.New(t)
			def := &ConnectRuntimeImageDefinition{
				PyVersion:     "3.8.16",
				OSVersion:     "ubuntu2204",
				QuartoVersion: "1.3.340",
				Repo:          "ghcr.io/rstudio/content-pro",
			}
			_, err := def.GenerateImageEntry()
			r.Error(err)
			r.ErrorIs(err, InvalidConnectRuntimeImageDefinitionError)
		})

		t.Run("missing os", func(t *testing.T) {
			r := require.New(t)
			def := &ConnectRuntimeImageDefinition{
				PyVersion:     "3.8.16",
				RVersion:      "3.6.3",
				QuartoVersion: "1.3.340",
				Repo:          "ghcr.io/rstudio/content-pro",
			}
			_, err := def.GenerateImageEntry()
			r.Error(err)
			r.ErrorIs(err, InvalidConnectRuntimeImageDefinitionError)
		})
	})
}

func TestPositContentRepoTagFormat(t *testing.T) {
	r := require.New(t)
	def := ConnectRuntimeImageDefinition{
		PyVersion: "3.15.3", RVersion: "4.6.2", OSVersion: "ubuntu2404", QuartoVersion: "1.8.25",
		Repo: "docker.io/posit/connect-content",
	}
	r.Equal("docker.io/posit/connect-content:R4.6.2-python3.15.3-ubuntu-24.04", def.MustGenerateImageEntry().Name)
	def.OSVersion = "ubuntu-22.04"
	r.Equal("docker.io/posit/connect-content:R4.6.2-python3.15.3-ubuntu-22.04", def.MustGenerateImageEntry().Name)
	def.Repo = "posit/connect-content"
	r.Equal("posit/connect-content:R4.6.2-python3.15.3-ubuntu-22.04", def.MustGenerateImageEntry().Name)
	// another repository keeps the older tag format
	def.Repo = "ghcr.io/rstudio/content-pro"
	def.OSVersion = "ubuntu2204"
	r.Equal("ghcr.io/rstudio/content-pro:r4.6.2-py3.15.3-ubuntu2204", def.MustGenerateImageEntry().Name)
}

// Every R and Python pair that ghcr.io/rstudio/content-pro published resolves to something that exists: either a
// docker.io/posit/connect-content tag (snapshot in testdata, read from the registry on 2026-12-16) or, where there
// is no equivalent, the old repository with the original tag.
func TestEveryLegacyContentProTagResolves(t *testing.T) {
	r := require.New(t)
	oldTags := readLines(t, "testdata/content-pro-tags.txt")
	published := map[string]bool{}
	for _, l := range readLines(t, "testdata/connect-content-published.txt") {
		published[l] = true
	}
	re := regexp.MustCompile(`^r(\d+\.\d+\.\d+)-py(\d+\.\d+\.\d+)-(ubuntu\d+|jammy|bionic|focal)$`)
	var moved, kept int
	for _, tag := range oldTags {
		m := re.FindStringSubmatch(tag)
		r.NotNil(m, tag)
		def, recognised := MapLegacyRuntime(ConnectRuntimeImageDefinition{
			RVersion: m[1], PyVersion: m[2], OSVersion: m[3], QuartoVersion: "1.4.557",
			Repo: "docker.io/posit/connect-content",
		})
		r.True(recognised, tag)
		entry, err := def.GenerateImageEntry()
		r.NoError(err, tag)
		if def.Repo == LegacyContentRepo {
			kept++
			r.Equal(LegacyContentRepo+":"+tag, entry.Name, tag)
			continue
		}
		moved++
		_, newTag, _ := strings.Cut(entry.Name, ":")
		r.True(published[newTag], "%s -> %s is not a published tag", tag, entry.Name)
		// the paths and versions in the entry belong to the image that is used
		r.Equal("/opt/R/"+def.RVersion+"/bin/R", entry.R.Installations[0].Path, tag)
		r.Equal("/opt/python/"+def.PyVersion+"/bin/python3", entry.Python.Installations[0].Path, tag)
		r.Equal(quartoLayout[def.QuartoVersion], entry.Quarto.Installations[0].Path, tag)
	}
	r.Equal(len(oldTags), moved+kept)
	// 8 Ubuntu 22.04 pairs, each published as ubuntu2204 and jammy, move; the rest stay (R before 4.2, Ubuntu 18.04)
	r.Equal(16, moved)
	r.Equal(len(oldTags)-16, kept)
}

// Where each Quarto version sits in the posit/connect-content images the mapping can produce, read by running
// each image (2026-12-16): 1.8.27 is versioned, 1.10.18 and 1.11.9 are not.
var quartoLayout = map[string]string{
	"1.8.27":  "/opt/quarto/1.8.27/bin/quarto",
	"1.10.18": "/opt/quarto/bin/quarto",
	"1.11.9":  "/opt/quarto/bin/quarto",
}

func TestMapLegacyRuntimeReportsUnknownPairs(t *testing.T) {
	r := require.New(t)
	unknown := ConnectRuntimeImageDefinition{RVersion: "4.4.9", PyVersion: "3.12.99", OSVersion: "ubuntu2204", Repo: "docker.io/posit/connect-content"}
	got, ok := MapLegacyRuntime(unknown)
	r.False(ok)
	r.Equal(unknown, got, "an unknown pair is returned unchanged")

	// a pair that already names a published image, and pairs on other systems, are fine
	_, ok = MapLegacyRuntime(ConnectRuntimeImageDefinition{RVersion: "4.4.3", PyVersion: "3.12.15", OSVersion: "ubuntu2204"})
	r.True(ok)
	_, ok = MapLegacyRuntime(ConnectRuntimeImageDefinition{RVersion: "4.6.2", PyVersion: "3.15.3", OSVersion: "ubuntu2404"})
	r.True(ok)
	_, ok = MapLegacyRuntime(ConnectRuntimeImageDefinition{RVersion: "4.1.3", PyVersion: "3.10.11", OSVersion: "jammy"})
	r.True(ok)
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}
