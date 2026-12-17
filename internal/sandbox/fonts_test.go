package sandbox

import (
	"encoding/xml"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fontconfig skips a file it can't parse with a warning nobody sees, and
// draws a name with the next font when the one asked for isn't there. So
// the file must parse, name only fonts the base installs, and sort where
// it wins: after 49-sansserif.conf (which gives unnamed text sans-serif)
// and 60-latin.conf, before 64-wqy-zenhei.conf.
func TestJapaneseFontsConf(t *testing.T) {
	b, err := imageFS.ReadFile("image/japanese-fonts.conf")
	if err != nil {
		t.Fatal(err)
	}
	var conf struct {
		XMLName xml.Name `xml:"fontconfig"`
		Aliases []struct {
			Family []string `xml:"family"`
			Prefer []string `xml:"prefer>family"`
		} `xml:"alias"`
		Matches []struct {
			Edits []string `xml:"edit>string"`
		} `xml:"match"`
	}
	if err := xml.Unmarshal(b, &conf); err != nil {
		t.Fatal(err)
	}
	var installed []string // by fonts-noto-cjk and fonts-morisawa-bizud-*
	for _, s := range []string{"Sans", "Serif", "Sans Mono"} {
		for _, r := range []string{"JP", "KR", "SC", "TC", "HK"} {
			installed = append(installed, "Noto "+s+" CJK "+r)
		}
	}
	installed = append(installed, "BIZ UDGothic", "BIZ UDPGothic", "BIZ UDMincho", "BIZ UDPMincho")
	var named []string
	seen := map[string]bool{}
	edits := 0
	for _, a := range conf.Aliases {
		// More than one would apply the alias to the first only.
		if len(a.Family) != 1 || len(a.Prefer) == 0 {
			t.Errorf("alias %v → %v: want one name and its replacement", a.Family, a.Prefer)
			continue
		}
		if seen[a.Family[0]] {
			t.Errorf("%q has two aliases", a.Family[0])
		}
		seen[a.Family[0]] = true
		named = append(named, a.Prefer...)
	}
	for _, m := range conf.Matches {
		named = append(named, m.Edits...)
		edits += len(m.Edits)
	}
	if len(conf.Aliases) == 0 || edits == 0 {
		t.Fatalf("read %d aliases and %d edits: the file's layout changed", len(conf.Aliases), edits)
	}
	for _, f := range named {
		if !slices.Contains(installed, f) {
			t.Errorf("%q is not a font the base installs", f)
		}
	}
	base, _ := os.ReadFile("image/base/Containerfile")
	for _, p := range []string{"fonts-noto-cjk", "fonts-morisawa-bizud-gothic", "fonts-morisawa-bizud-mincho"} {
		if !strings.Contains(string(base), p) {
			t.Errorf("the base doesn't install %s", p)
		}
	}

	cf, _ := os.ReadFile("image/Containerfile")
	m := regexp.MustCompile(`(?m)^COPY japanese-fonts\.conf /etc/fonts/conf\.d/(\S+\.conf)$`).FindSubmatch(cf)
	if m == nil {
		t.Fatal("the agent layer doesn't copy japanese-fonts.conf into /etc/fonts/conf.d")
	}
	if name := string(m[1]); name <= "60-latin.conf" || name >= "64-wqy-zenhei.conf" {
		t.Errorf("%s doesn't sort between 60-latin.conf and 64-wqy-zenhei.conf", name)
	}
}

// LibreOffice reads every .xcd in its share/registry, and skips one it
// can't parse.
func TestJapaneseLibreOfficeConf(t *testing.T) {
	b, err := imageFS.ReadFile("image/japanese-libreoffice.xcd")
	if err != nil {
		t.Fatal(err)
	}
	var conf struct {
		XMLName xml.Name `xml:"data"`
		Props   []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:"value"`
		} `xml:"component-data>node>prop"`
	}
	if err := xml.Unmarshal(b, &conf); err != nil {
		t.Fatal(err)
	}
	if len(conf.Props) != 1 || conf.Props[0].Name != "DefaultLocale_CJK" || conf.Props[0].Value != "ja-JP" {
		t.Errorf("props: %+v", conf.Props)
	}
	cf, _ := os.ReadFile("image/Containerfile")
	if !regexp.MustCompile(`(?m)^COPY japanese-libreoffice\.xcd /usr/lib/libreoffice/share/registry/\S+\.xcd$`).Match(cf) {
		t.Error("the agent layer doesn't copy japanese-libreoffice.xcd into LibreOffice's share/registry")
	}
}
