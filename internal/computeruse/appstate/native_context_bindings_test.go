package appstate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
)

func TestNativeContextBindingsMissingSymbol(t *testing.T) {
	title, err := loadContextTitleFunctions()
	if err != nil {
		t.Fatal(err)
	}
	scalar, err := loadContextScalarObservationFunctions()
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range []string{"CFDictionaryGetCount", "CFDictionaryGetKeysAndValues", "CFRetain", "objc_getClass", "sel_registerName", "class_getSuperclass", "class_getInstanceMethod", "class_getClassMethod", "objc_msgSend", "objc_autoreleasePoolPush", "objc_autoreleasePoolPop"} {
		t.Run(symbol, func(t *testing.T) {
			var opened, closed []uintptr
			sentinel := errors.New("missing controlled symbol")
			loader := contextTitleLoader{
				open: func(p string, flags int) (uintptr, error) {
					h, e := purego.Dlopen(p, flags)
					if e == nil {
						opened = append(opened, h)
					}
					return h, e
				},
				symbol: func(h uintptr, n string) (uintptr, error) {
					if n == symbol {
						return 0, sentinel
					}
					return purego.Dlsym(h, n)
				},
				register: purego.RegisterFunc,
				close:    func(h uintptr) error { closed = append(closed, h); return purego.Dlclose(h) },
			}
			f, e := openNativeContextFunctions(loader, title, scalar)
			if f != nil || !errors.Is(e, sentinel) {
				t.Fatalf("missing symbol returned %v,%v", f, e)
			}
			if len(opened) != len(closed) {
				t.Fatal("partial handle leak")
			}
			for i, h := range opened {
				if closed[len(closed)-1-i] != h {
					t.Fatal("incorrect unwind order")
				}
			}
		})
	}
}

func TestNativeContextActualBundle(t *testing.T) {
	f, err := loadNativeContextFunctions()
	if err != nil {
		t.Fatal(err)
	}
	h, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(h)
	var createURL func(uintptr, *byte, int, bool) uintptr
	loader := contextTitleLoader{symbol: purego.Dlsym, register: purego.RegisterFunc}
	if err := bindContextTitleFunction(loader, h, "CFURLCreateFromFileSystemRepresentation", &createURL); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, plist string
		want        bool
	}{
		{"http", `<key>CFBundleURLTypes</key><array><dict><key>CFBundleURLSchemes</key><array><string>http</string></array></dict></array>`, true},
		{"principal", `<key>NSPrincipalClass</key><string>BrowserCrApplication</string>`, true},
		{"wrong principal", `<key>NSPrincipalClass</key><string>browsercrapplication</string>`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "Fixture.bundle")
			if err := os.MkdirAll(filepath.Join(dir, "Contents"), 0755); err != nil {
				t.Fatal(err)
			}
			plist := `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>test.appshot.context</string>` + tt.plist + `</dict></plist>`
			if err := os.WriteFile(filepath.Join(dir, "Contents", "Info.plist"), []byte(plist), 0644); err != nil {
				t.Fatal(err)
			}
			b := []byte(dir)
			url := createURL(0, &b[0], len(b), true)
			if url == 0 {
				t.Fatal("url")
			}
			defer f.title.release(url)
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			pool := f.poolPush()
			defer f.poolPop(pool)
			allocated := f.object(f.bundleClass, f.alloc)
			bundle := f.objectArg(allocated, f.initURL, url)
			if bundle == 0 {
				t.Fatal("bundle")
			}
			defer f.title.release(bundle)
			a := contextAdapterTest(t, context.Background())
			got, err := a.bundle(context.Background(), bundle)
			if err != nil || got != tt.want {
				t.Fatalf("bundle: %v,%v want %v", got, err, tt.want)
			}
		})
	}
}

func TestNativeContextBindingsUnavailableBoundaries(t *testing.T) {
	title, err := loadContextTitleFunctions()
	if err != nil {
		t.Fatal(err)
	}
	scalar, err := loadContextScalarObservationFunctions()
	if err != nil {
		t.Fatal(err)
	}
	for _, boundary := range []string{"class", "selector", "class method", "instance method", "registration"} {
		t.Run(boundary, func(t *testing.T) {
			names := map[uintptr]string{}
			var opened, closed []uintptr
			loader := contextTitleLoader{
				open: func(p string, flags int) (uintptr, error) {
					h, e := purego.Dlopen(p, flags)
					if e == nil {
						opened = append(opened, h)
					}
					return h, e
				},
				symbol: func(h uintptr, name string) (uintptr, error) {
					p, e := purego.Dlsym(h, name)
					names[p] = name
					return p, e
				},
				register: func(target any, p uintptr) {
					if boundary == "registration" {
						panic("controlled registration failure")
					}
					purego.RegisterFunc(target, p)
					switch names[p] {
					case "objc_getClass":
						if boundary == "class" {
							*target.(*func(string) uintptr) = func(string) uintptr { return 0 }
						}
					case "sel_registerName":
						if boundary == "selector" {
							*target.(*func(string) uintptr) = func(string) uintptr { return 0 }
						}
					case "class_getClassMethod":
						if boundary == "class method" {
							*target.(*func(uintptr, uintptr) uintptr) = func(uintptr, uintptr) uintptr { return 0 }
						}
					case "class_getInstanceMethod":
						if boundary == "instance method" {
							*target.(*func(uintptr, uintptr) uintptr) = func(uintptr, uintptr) uintptr { return 0 }
						}
					}
				},
				close: func(h uintptr) error { closed = append(closed, h); return purego.Dlclose(h) },
			}
			f, e := openNativeContextFunctions(loader, title, scalar)
			if f != nil || e == nil {
				t.Fatalf("unavailable %s admitted", boundary)
			}
			if len(opened) != len(closed) {
				t.Fatal("partial handle leak")
			}
			for i, h := range opened {
				if closed[len(closed)-1-i] != h {
					t.Fatal("incorrect unwind order")
				}
			}
		})
	}
}
