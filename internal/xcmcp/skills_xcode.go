package xcmcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// xcodeSkillsExportTimeout bounds a single `xcrun mcpbridge run-agent skills export` run.
const xcodeSkillsExportTimeout = 15 * time.Second

var (
	xcodeSkillsMu          sync.Mutex
	xcodeSkillsLoadedKey   string
	xcodeSkillsLoaded      []loadedSkill
	xcodeSkillsCacheRootFn = defaultXcodeSkillsCacheRoot
	xcodeSkillsExportFn    = exportXcodeSkillsCommand
)

type loadedSkill struct {
	entry skillEntry
	files map[string][]byte // relative slash path (e.g. "SKILL.md", "references/foo.md") -> bytes
}

func defaultXcodeSkillsCacheRoot() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "xcmcp", "xcode-skills"), nil
}

func exportXcodeSkillsCommand(ctx context.Context, outputDir string) error {
	cmd := exec.CommandContext(ctx, "xcrun", "mcpbridge", "run-agent", "skills", "export", "--output-dir", outputDir)
	if devDir := activeXcodeDeveloperDir(); devDir != "" {
		cmd.Env = append(os.Environ(), "DEVELOPER_DIR="+devDir)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("xcrun mcpbridge run-agent skills export: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func xcodeSkillsFingerprintKey() string {
	fp, err := xcodeFingerprint()
	if err != nil || fp == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(fp))
	return hex.EncodeToString(sum[:8])
}

// loadXcodeSkills lazily exports and caches Xcode's embedded skills keyed by
// the active Xcode bundle fingerprint. Errors are logged and treated as empty
// so embedded xcmcp skills always remain available.
func loadXcodeSkills(ctx context.Context) []loadedSkill {
	key := xcodeSkillsFingerprintKey()
	if key == "" {
		return nil
	}

	xcodeSkillsMu.Lock()
	defer xcodeSkillsMu.Unlock()

	if xcodeSkillsLoadedKey == key {
		return xcodeSkillsLoaded
	}

	cacheRoot, err := xcodeSkillsCacheRootFn()
	if err != nil {
		slog.Debug("xcode skills cache dir unavailable", "err", err)
		return nil
	}
	targetDir := filepath.Join(cacheRoot, key)
	if !dirHasSkills(targetDir) {
		if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
			slog.Debug("xcode skills cache mkdir failed", "err", err)
			return nil
		}
		tmpDir, err := os.MkdirTemp(cacheRoot, key+".tmp-*")
		if err != nil {
			slog.Debug("xcode skills temp dir failed", "err", err)
			return nil
		}
		exportCtx, cancel := context.WithTimeout(ctx, xcodeSkillsExportTimeout)
		exportErr := xcodeSkillsExportFn(exportCtx, tmpDir)
		cancel()
		if exportErr != nil {
			_ = os.RemoveAll(tmpDir)
			slog.Debug("xcode skills export skipped", "err", exportErr)
			xcodeSkillsLoadedKey = key
			xcodeSkillsLoaded = nil
			return nil
		}
		if err := os.Rename(tmpDir, targetDir); err != nil {
			// Another process may have populated targetDir concurrently.
			_ = os.RemoveAll(tmpDir)
			if !dirHasSkills(targetDir) {
				slog.Debug("xcode skills cache rename failed", "err", err)
				return nil
			}
		}
	}

	skills, err := scanSkillsDir(targetDir)
	if err != nil {
		slog.Debug("xcode skills scan failed", "dir", targetDir, "err", err)
		return nil
	}
	xcodeSkillsLoadedKey = key
	xcodeSkillsLoaded = skills
	return skills
}

func dirHasSkills(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err == nil {
			return true
		}
	}
	return false
}

func scanSkillsDir(root string) ([]loadedSkill, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []loadedSkill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		skillDir := filepath.Join(root, e.Name())
		skillMDPath := filepath.Join(skillDir, "SKILL.md")
		skillMD, err := os.ReadFile(skillMDPath)
		if err != nil {
			continue
		}
		fm := parseSkillFrontmatter(skillMD)
		name := fm["name"]
		if name == "" {
			name = e.Name()
		}
		desc := fm["description"]
		files := make(map[string][]byte)
		var relPaths []string
		err = filepath.WalkDir(skillDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			rel, err := filepath.Rel(skillDir, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(filepath.Base(rel), ".") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[rel] = data
			relPaths = append(relPaths, rel)
			return nil
		})
		if err != nil {
			return nil, err
		}
		sort.Slice(relPaths, func(i, j int) bool {
			if relPaths[i] == "SKILL.md" {
				return true
			}
			if relPaths[j] == "SKILL.md" {
				return false
			}
			return relPaths[i] < relPaths[j]
		})
		resources := make([]skillFile, 0, len(relPaths))
		for _, rel := range relPaths {
			data := files[rel]
			sum := sha256.Sum256(data)
			resources = append(resources, skillFile{
				URI:    skillURI(name, rel),
				Digest: "sha256:" + hex.EncodeToString(sum[:]),
				Size:   len(data),
			})
		}
		out = append(out, loadedSkill{
			entry: skillEntry{
				URI: skillURI(name, "SKILL.md"),
				Frontmatter: map[string]string{
					"name":        name,
					"description": desc,
				},
				Resources: resources,
			},
			files: files,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].entry.Frontmatter["name"] < out[j].entry.Frontmatter["name"]
	})
	return out, nil
}

// parseSkillFrontmatter extracts simple key: value pairs from a leading YAML
// frontmatter block (`---` ... `---`).
func parseSkillFrontmatter(data []byte) map[string]string {
	res := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	if !sc.Scan() || strings.TrimSpace(sc.Text()) != "---" {
		return res
	}
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "---" {
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k != "" && v != "" {
			res[k] = v
		}
	}
	return res
}

// allSkills returns embedded xcmcp skills followed by any lazily exported
// Xcode skills whose names do not collide with embedded skills.
func allSkills(ctx context.Context) ([]loadedSkill, error) {
	seen := make(map[string]bool, len(embeddedSkills))
	out := make([]loadedSkill, 0, len(embeddedSkills))
	for _, sk := range embeddedSkills {
		data, err := skillsFS.ReadFile("skills/" + sk.File)
		if err != nil {
			return nil, err
		}
		e, err := newSkillEntry(sk)
		if err != nil {
			return nil, err
		}
		seen[sk.Name] = true
		out = append(out, loadedSkill{
			entry: e,
			files: map[string][]byte{"SKILL.md": data},
		})
	}
	for _, xk := range loadXcodeSkills(ctx) {
		name := xk.entry.Frontmatter["name"]
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, xk)
	}
	return out, nil
}
