package appshot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Export publishes a private artifact directory without replacing an existing path.
func Export(ctx context.Context, directory string, result Result) error {
	return ExportChecked(ctx, directory, result, nil)
}

// ExportChecked calls check after preparing all files and immediately before
// atomic publication. A rejected check removes staging without publishing.
// The caller supplies live authorization; Export alone validates owned data.
// Contexts larger than 1 MiB are rejected before staging.
func ExportChecked(ctx context.Context, directory string, result Result, check func(context.Context) error) error {
	return exportChecked(ctx, directory, result, check, writeExportFile)
}

func writeExportFile(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func exportChecked(ctx context.Context, directory string, result Result, check func(context.Context) error, writeFile func(*os.Root, string, []byte) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if result.Version != 1 || result.AppshotID == "" {
		return errors.New("invalid attachment metadata")
	}
	if err := validateContext(result); err != nil {
		return err
	}
	if result.Image == nil && len(result.PNG) > 0 {
		return errors.New("pixels without image metadata")
	}
	if result.Image != nil && (result.Image.MIMEType != "image/png" || result.Image.Metadata.TargetWindow != result.Window.WindowID) {
		return errors.New("image identity mismatch")
	}
	dest, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	parent := filepath.Dir(dest)
	p, err := openExportRoot(parent)
	if err != nil {
		return fmt.Errorf("export parent: %w", err)
	}
	defer p.Close()
	nonce := make([]byte, 16)
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	stage := ".appshot-" + hex.EncodeToString(nonce)
	if err = p.Mkdir(stage, 0700); err != nil {
		return err
	}
	identity, err := p.Lstat(stage)
	if err != nil {
		return err
	}
	// Never recursively clean a mutable name in the outer parent. Even if a
	// writer substitutes that name, cleanup can only remove an empty entry.
	defer func() {
		if exportStageMatches(p, stage, identity) == nil {
			p.Remove(stage)
		}
	}()
	container, err := p.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer container.Close()
	source, err := container.Open(".")
	if err != nil {
		return err
	}
	defer source.Close()
	opened, err := source.Stat()
	if err != nil {
		return err
	}
	if !identity.IsDir() || identity.Mode().Perm() != 0700 || !os.SameFile(identity, opened) {
		return errors.New("export staging directory changed")
	}
	if err := container.Mkdir("payload", 0700); err != nil {
		return err
	}
	// This root remains bound to the prepared container if its outer name is
	// moved. A moved empty container may remain; its replacement is untouched.
	defer container.RemoveAll("payload")
	root, err := container.OpenRoot("payload")
	if err != nil {
		return err
	}
	defer root.Close()
	write := func(name string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return writeFile(root, name, data)
	}
	if result.Image != nil {
		if err := ValidatePNG(result.PNG, &result.Image.Metadata); err != nil {
			return err
		}
		if err := validateWindowImage(result.Window, &result.Image.Metadata); err != nil {
			return err
		}
	}
	if err = write("context.txt", []byte(result.Context)); err != nil {
		return err
	}
	// Keep the opaque image name in the attachment and provide its local file mapping.
	envelope := struct {
		Result
		ImageFile string `json:"image_file,omitempty"`
	}{Result: result}
	if result.Image != nil {
		envelope.ImageFile = "image.png"
	}
	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err = write("metadata.json", data); err != nil {
		return err
	}
	if result.Image != nil {
		if err = write("image.png", result.PNG); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Pin the destination parent separately from the private source container.
	parentFile, err := p.Open(".")
	if err != nil {
		return err
	}
	defer parentFile.Close()
	if check != nil {
		if err := check(ctx); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := exportStageMatches(p, stage, identity); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return renameNoReplace(source, "payload", parentFile, filepath.Base(dest))
}

func exportStageMatches(parent *os.Root, name string, identity os.FileInfo) error {
	current, err := parent.Lstat(name)
	if err != nil || !current.IsDir() || !os.SameFile(identity, current) {
		return errors.New("export staging directory changed")
	}
	return nil
}
