package project

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Type int

const (
	TypeProject Type = iota
	TypeWorkspace
)

func (t Type) String() string {
	switch t {
	case TypeProject:
		return "project"
	case TypeWorkspace:
		return "workspace"
	default:
		return "unknown"
	}
}

type Project struct {
	Path string
	Name string
	Type Type
}

// Open parses a project or workspace at the given path.
func Open(path string) (*Project, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("path %s is not a directory", path)
	}

	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	p := &Project{
		Path: path,
		Name: name,
	}

	ext := filepath.Ext(path)
	switch ext {
	case ".xcodeproj":
		p.Type = TypeProject
	case ".xcworkspace":
		p.Type = TypeWorkspace
	default:
		return nil, fmt.Errorf("unsupported project type: %s", ext)
	}

	return p, nil
}

// Discover finds Xcode projects and workspaces under root, skipping hidden and build directories.
func Discover(root string) ([]Project, error) {
	var projects []Project

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}

		name := d.Name()
		// Skip hidden dirs and common build dirs
		if strings.HasPrefix(name, ".") || name == "derived_data" || name == "build" || name == "Pods" || name == "Carthage" {
			return filepath.SkipDir
		}

		if strings.HasSuffix(name, ".xcodeproj") {
			projects = append(projects, Project{
				Path: path,
				Name: strings.TrimSuffix(name, ".xcodeproj"),
				Type: TypeProject,
			})
			return filepath.SkipDir // Don't look inside xcodeproj
		}
		if strings.HasSuffix(name, ".xcworkspace") {
			// For workspaces, we might want to check if it's the internal project.xcworkspace
			// which is inside .xcodeproj. We should usually skip those as "standalone" workspaces
			// if we already found the project.
			// But valid workspaces also exist.
			// Heuristic: if parent is .xcodeproj, skip.
			dir := filepath.Dir(path)
			if strings.HasSuffix(dir, ".xcodeproj") {
				return filepath.SkipDir
			}

			projects = append(projects, Project{
				Path: path,
				Name: strings.TrimSuffix(name, ".xcworkspace"),
				Type: TypeWorkspace,
			})
			return filepath.SkipDir
		}
		return nil
	})

	return projects, err
}
