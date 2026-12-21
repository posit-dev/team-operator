package product

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"gopkg.in/yaml.v3"
)

var InvalidConnectRuntimeImageDefinitionError = errors.New("invalid connect runtime image definition")

type RuntimeYAML struct {
	Name   string                  `yaml:"name"`
	Images []RuntimeYAMLImageEntry `yaml:"images"`
}

type RuntimeYAMLImageEntry struct {
	Name   string             `yaml:"name"`
	Python RuntimeYAMLSection `yaml:"python,omitempty"`
	R      RuntimeYAMLSection `yaml:"r,omitempty"`
	Quarto RuntimeYAMLSection `yaml:"quarto,omitempty"`
}

type RuntimeYAMLSection struct {
	Installations []RuntimeYAMLInstallation `yaml:"installations,omitempty"`
}

type RuntimeYAMLInstallation struct {
	Path    string `yaml:"path"`
	Version string `yaml:"version"`
}

type ConnectRuntimeDefinition struct {
	Images []RuntimeYAMLImageEntry `yaml:"images"`
}

func (d *ConnectRuntimeDefinition) BuildDefaultRuntimeYAML() (string, error) {
	rObj := RuntimeYAML{
		Name:   "Kubernetes",
		Images: d.Images,
	}
	if yamlBytes, err := yaml.Marshal(rObj); err != nil {
		return "", err
	} else {
		return string(yamlBytes), nil
	}
}

type ConnectRuntimeImageDefinition struct {
	PyVersion     string
	RVersion      string
	OSVersion     string
	QuartoVersion string
	Repo          string
	TagOverride   string
}

func (r *ConnectRuntimeImageDefinition) MustGenerateImageEntry() RuntimeYAMLImageEntry {
	if ent, err := r.GenerateImageEntry(); err != nil {
		panic(err)
	} else {
		return ent
	}
}

func (r *ConnectRuntimeImageDefinition) GenerateImageEntry() (RuntimeYAMLImageEntry, error) {
	tag := r.TagOverride
	if tag == "" {
		if r.PyVersion == "" {
			return RuntimeYAMLImageEntry{}, errors.Wrap(InvalidConnectRuntimeImageDefinitionError, "missing python version defined")
		}
		if r.RVersion == "" {
			return RuntimeYAMLImageEntry{}, errors.Wrap(InvalidConnectRuntimeImageDefinitionError, "missing R version defined")
		}
		if r.OSVersion == "" {
			return RuntimeYAMLImageEntry{}, errors.Wrap(InvalidConnectRuntimeImageDefinitionError, "missing OS version defined")
		}
		tag = r.defaultTag()
	}

	optionalR := RuntimeYAMLSection{}
	if r.RVersion != "" {
		optionalR = RuntimeYAMLSection{Installations: []RuntimeYAMLInstallation{
			{
				Path:    fmt.Sprintf("/opt/R/%s/bin/R", r.RVersion),
				Version: r.RVersion,
			},
		}}
	}

	optionalPython := RuntimeYAMLSection{}
	if r.PyVersion != "" {
		optionalPython = RuntimeYAMLSection{Installations: []RuntimeYAMLInstallation{
			{
				Path:    fmt.Sprintf("/opt/python/%s/bin/python3", r.PyVersion),
				Version: r.PyVersion,
			},
		}}
	}

	optionalQuarto := RuntimeYAMLSection{}
	if r.QuartoVersion != "" {
		optionalQuarto = RuntimeYAMLSection{Installations: []RuntimeYAMLInstallation{
			{
				Path:    r.quartoPath(),
				Version: r.QuartoVersion,
			},
		},
		}
	}

	return RuntimeYAMLImageEntry{
		Name:   fmt.Sprintf("%s:%s", r.Repo, tag),
		Python: optionalPython,
		R:      optionalR,
		Quarto: optionalQuarto,
	}, nil
}

// IsPositContentRepo is true for ghcr.io/posit-dev/connect-content and docker.io/posit/connect-content (the same
// images in two registries), whose tags are named R<version>-python<version>-<os> rather than the older
// r<version>-py<version>-<os>.
func IsPositContentRepo(repo string) bool {
	if repo == "ghcr.io/posit-dev/connect-content" {
		return true
	}
	repo = strings.TrimPrefix(strings.TrimPrefix(repo, "docker.io/"), "index.docker.io/")
	return repo == "posit/connect-content"
}

// defaultTag builds the image tag from the R, Python and OS versions.
func (r *ConnectRuntimeImageDefinition) defaultTag() string {
	if IsPositContentRepo(r.Repo) {
		os := r.OSVersion
		if m := compactOS.FindStringSubmatch(os); m != nil {
			os = fmt.Sprintf("ubuntu-%s.%s", m[1], m[2])
		}
		switch os {
		case "jammy":
			os = "ubuntu-22.04"
		case "noble":
			os = "ubuntu-24.04"
		}
		return fmt.Sprintf("R%s-python%s-%s", r.RVersion, r.PyVersion, os)
	}
	return fmt.Sprintf("r%s-py%s-%s", r.RVersion, r.PyVersion, r.OSVersion)
}

// quartoPath is where the image has Quarto. The old content-pro images and the older docker.io/posit/connect-content
// images (Quarto before 1.10, checked on 1.8.27) keep it at /opt/quarto/<version>/bin/quarto; newer
// connect-content images (checked on 1.10.18 and 1.11.9) keep it at /opt/quarto/bin/quarto.
func (r *ConnectRuntimeImageDefinition) quartoPath() string {
	if IsPositContentRepo(r.Repo) && quartoMinor(r.QuartoVersion) >= 10 {
		return "/opt/quarto/bin/quarto"
	}
	return fmt.Sprintf("/opt/quarto/%s/bin/quarto", r.QuartoVersion)
}

// quartoMinor is the minor number of a Quarto version such as 1.10.18; 0 when it cannot be read.
func quartoMinor(v string) int {
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return 0
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0
	}
	return n
}

// LegacyContentRepo is the old default runtime image repository. It stops being published at the end of 2026.
const LegacyContentRepo = "ghcr.io/rstudio/content-pro"

type publishedRuntime struct{ R, Py, Quarto string }

// legacyRuntimeMap maps every R and Python pair that ghcr.io/rstudio/content-pro published for Ubuntu 22.04
// (ubuntu2204 and jammy) to the closest image in posit/connect-content: the same R minor and Python
// minor, the same R patch when it exists, otherwise the newest. The posit images carry exactly one R and one
// Python (at /opt/R/<version> and /opt/python/<version>) and use their own Quarto, so the versions in the
// runtime.yaml entry come from this table, not from the request. Quarto versions were read from the image
// labels on 2026-12-16.
var legacyRuntimeMap = map[string]publishedRuntime{
	"4.2.2|3.11.3": {"4.2.3", "3.11.16", "1.10.18"},
	"4.2.3|3.11.9": {"4.2.3", "3.11.16", "1.10.18"},
	"4.3.3|3.12.3": {"4.3.3", "3.12.14", "1.10.18"},
	"4.4.0|3.12.3": {"4.4.3", "3.12.15", "1.10.18"},
	"4.4.1|3.12.4": {"4.4.3", "3.12.15", "1.10.18"},
	"4.4.2|3.13.1": {"4.4.3", "3.13.18", "1.11.9"},
	"4.5.1|3.13.5": {"4.5.3", "3.13.18", "1.11.9"},
	"4.5.2|3.13.9": {"4.5.2", "3.13.12", "1.8.27"},
}

// legacyOnlyRuntimes are old Ubuntu 22.04 pairs with no equivalent in posit/connect-content, which
// starts at R 4.2: R 3.6, 4.0 and 4.1. They stay on the old repository, which keeps working until it is withdrawn.
var legacyOnlyRuntimes = map[string]bool{
	"3.6.3|3.8.16": true, "3.6.3|3.8.19": true,
	"4.0.5|3.9.16": true, "4.0.5|3.9.19": true,
	"4.1.3|3.10.11": true, "4.1.3|3.10.14": true,
}

var compactOS = regexp.MustCompile(`^ubuntu(\d\d)(\d\d)$`)

// publishedPairs are the R and Python pairs that posit/connect-content publishes for Ubuntu 22.04; a
// request that already names one of them needs no mapping.
var publishedPairs = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range legacyRuntimeMap {
		m[p.R+"|"+p.Py] = true
	}
	return m
}()

// MapLegacyRuntime is applied to runtime images on a posit connect-content repository (including ones that named the
// old default repository, which is read as the new default). A pair the old repository
// published is moved to its closest posit/connect-content image (or kept on the old repository when there is
// none: Ubuntu 18.04 and R before 4.2). A pair that already names a published posit image is used as given.
//
// Contract: any other Ubuntu 22.04 pair (not in legacyRuntimeMap, legacyOnlyRuntimes or the published pairs) is
// returned unchanged and probably names a tag that does not exist. The second result is false for exactly that
// case so the caller can warn; it is true for everything else.
func MapLegacyRuntime(d ConnectRuntimeImageDefinition) (ConnectRuntimeImageDefinition, bool) {
	key := d.RVersion + "|" + d.PyVersion
	switch d.OSVersion {
	case "ubuntu1804", "bionic":
		d.Repo = LegacyContentRepo
		return d, true
	case "ubuntu2204", "jammy", "ubuntu-22.04":
		if legacyOnlyRuntimes[key] {
			d.Repo = LegacyContentRepo
			return d, true
		}
		if m, ok := legacyRuntimeMap[key]; ok {
			d.RVersion, d.PyVersion, d.QuartoVersion = m.R, m.Py, m.Quarto
			return d, true
		}
		return d, publishedPairs[key]
	}
	return d, true
}
