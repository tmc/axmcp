package appshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
	cg "github.com/tmc/apple/coregraphics"
	imageio "github.com/tmc/apple/imageio"
	"github.com/tmc/axmcp/internal/computeruse"
	"runtime"
)

func TestResizeBinder(t *testing.T) {
	for _, test := range []struct {
		name         string
		openFail     int
		symbolFail   string
		zero         bool
		registration bool
		wantClosed   []uintptr
	}{
		{name: "success"},
		{name: "first open", openFail: 1},
		{name: "second open", openFail: 2, wantClosed: []uintptr{1}},
		{name: "third open", openFail: 3, wantClosed: []uintptr{2, 1}},
		{name: "cleanup symbol", symbolFail: "CFRelease", wantClosed: []uintptr{1}},
		{name: "zero symbol", symbolFail: "CGContextDrawImage", zero: true, wantClosed: []uintptr{3, 2, 1}},
		{name: "registration rejection", symbolFail: "CGContextDrawImage", registration: true, wantClosed: []uintptr{3, 2, 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			opens, registrations := 0, 0
			var closed []uintptr
			var symbolName string
			loader := resizeLoader{
				open: func(string, int) (uintptr, error) {
					opens++
					if opens == test.openFail {
						return 0, errors.New("open failed")
					}
					return uintptr(opens), nil
				},
				symbol: func(_ uintptr, name string) (uintptr, error) {
					symbolName = name
					if name == test.symbolFail && !test.registration {
						if test.zero {
							return 0, nil
						}
						return 0, errors.New("symbol failed")
					}
					return 1, nil
				},
				register: func(any, uintptr) {
					if test.registration && symbolName == test.symbolFail {
						panic("registration rejected")
					}
					registrations++
				},
				close: func(h uintptr) error { closed = append(closed, h); return nil },
			}
			f, err := openResizeFunctions(loader)
			if test.name == "success" {
				if err != nil || f == nil || registrations != 27 {
					t.Fatalf("table=%v registrations=%d err=%v", f, registrations, err)
				}
			} else if err == nil || f != nil {
				t.Fatalf("table=%v err=%v", f, err)
			}
			if !reflect.DeepEqual(closed, test.wantClosed) {
				t.Fatalf("closed %v, want %v", closed, test.wantClosed)
			}
		})
	}
}

func resizeTestPNG(t *testing.T, w, h int, gray bool) []byte {
	t.Helper()
	var raster image.Image
	if gray {
		raster = image.NewGray(image.Rect(0, 0, w, h))
	} else {
		raster = image.NewNRGBA(image.Rect(0, 0, w, h))
	}
	var b bytes.Buffer
	if err := png.Encode(&b, raster); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func fixPNGCRC(data []byte) { binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29])) }

func resizeTestMetadata(data []byte, w, h int) *computeruse.ScreenshotInfo {
	hash := sha256.Sum256(data)
	return &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", hash), SourceKind: "window", TargetWindow: 9, Width: w, Height: h, GlobalRect: computeruse.CaptureRect{Width: 1200, Height: 900}, ScaleX: float64(w) / 1200, ScaleY: float64(h) / 900, Displays: []computeruse.DisplayInfo{{ID: 1, PixelWidth: 1920, PixelHeight: 1080, Bounds: computeruse.CaptureRect{Width: 1920, Height: 1080}}}}
}

func TestResizeAdmission(t *testing.T) {
	noop := resizeTestPNG(t, 20, 10, true)
	smallInfo := resizeTestMetadata(noop, 20, 10)
	loads := 0
	load := func() (*resizeFunctions, error) { loads++; return nil, errors.New("not available") }
	output, info, err := resizeCapturePNGWith(context.Background(), noop, smallInfo, load)
	if err != nil || loads != 0 || !bytes.Equal(output, noop) || info == smallInfo || &info.Displays[0] == &smallInfo.Displays[0] {
		t.Fatalf("noop loads=%d info=%v err=%v", loads, info, err)
	}
	info.Displays[0].ID = 3
	if smallInfo.Displays[0].ID != 1 {
		t.Fatal("mutated source displays")
	}
	large := resizeTestPNG(t, 1200, 900, true)
	if _, _, err := resizeCapturePNGWith(context.Background(), large, resizeTestMetadata(large, 1200, 900), load); ErrorCode(err) != "image_unavailable" || loads != 0 {
		t.Fatalf("gray loads=%d err=%v", loads, err)
	}
	// Rewrite a valid IHDR with excessive dimensions. Admission must precede full
	// raster validation; neither a large buffer nor an OS decoder is necessary.
	limit := bytes.Clone(large)
	limit[16], limit[17], limit[18], limit[19] = 0, 0, 0x13, 0x88
	limit[20], limit[21], limit[22], limit[23] = 0, 0, 0x0f, 0xa0
	// png.DecodeConfig validates the IHDR checksum.
	fixPNGCRC(limit)
	if _, _, err := resizeCapturePNGWith(context.Background(), limit, nil, load); ErrorCode(err) != "resource_limit" || loads != 0 {
		t.Fatalf("limit loads=%d err=%v", loads, err)
	}
	badInfo := *smallInfo
	badInfo.ImageID = "wrong"
	if _, _, err := resizeCapturePNGWith(context.Background(), noop, &badInfo, load); ErrorCode(err) != "image_unavailable" || loads != 0 {
		t.Fatalf("identity loads=%d err=%v", loads, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := resizeCapturePNGWith(ctx, noop, smallInfo, load); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// This fake exercises acquisition and cancellation boundaries without OS objects.
type resizeFake struct {
	f          resizeFunctions
	live       map[uintptr]string
	calls      []string
	counts     map[string]int
	next       uintptr
	images     map[cg.CGImageRef]int
	imageCount int
	fail       string
	cancelAt   string
	cancel     context.CancelFunc
	output     []byte
}

func newResizeFake(t *testing.T) *resizeFake {
	t.Helper()
	s := &resizeFake{live: make(map[uintptr]string), counts: make(map[string]int), images: make(map[cg.CGImageRef]int), output: resizeTestPNG(t, 1024, 768, false)}
	step := func(name string) bool {
		s.counts[name]++
		name = fmt.Sprintf("%s#%d", name, s.counts[name])
		s.calls = append(s.calls, name)
		if name == s.cancelAt {
			s.cancel()
		}
		return name == s.fail
	}
	acquire := func(name string) uintptr {
		if step(name) {
			return 0
		}
		s.next++
		s.live[s.next] = name
		return s.next
	}
	release := func(h uintptr) {
		if _, ok := s.live[h]; !ok {
			t.Errorf("release unowned %d", h)
		}
		delete(s.live, h)
	}
	s.f = resizeFunctions{
		dataCreate: func(cf.CFAllocatorRef, *byte, cf.CFIndex) cf.CFDataRef { return cf.CFDataRef(acquire("data")) },
		dataMutable: func(cf.CFAllocatorRef, cf.CFIndex) cf.CFMutableDataRef {
			return cf.CFMutableDataRef(acquire("mutable"))
		},
		dataLength: func(cf.CFDataRef) cf.CFIndex {
			if step("length") {
				return -1
			}
			return len(s.output)
		},
		dataPointer: func(cf.CFDataRef) *byte {
			if step("pointer") {
				return nil
			}
			return unsafe.SliceData(s.output)
		},
		release: release,
		equal:   func(uintptr, uintptr) bool { return !step("equal") },
		stringCreate: func(cf.CFAllocatorRef, *byte, cf.CFIndex, cf.CFStringEncoding, bool) cf.CFStringRef {
			return cf.CFStringRef(acquire("string"))
		},
		sourceCreate: func(cf.CFDataRef, cf.CFDictionaryRef) imageio.CGImageSourceRef {
			return imageio.CGImageSourceRef(acquire("source"))
		},
		sourceImage: func(imageio.CGImageSourceRef, uintptr, cf.CFDictionaryRef) cg.CGImageRef {
			h := cg.CGImageRef(acquire("image"))
			if h != 0 {
				s.imageCount++
				s.images[h] = s.imageCount
			}
			return h
		},
		destCreate: func(cf.CFMutableDataRef, cf.CFStringRef, uintptr, cf.CFDictionaryRef) imageio.CGImageDestinationRef {
			return imageio.CGImageDestinationRef(acquire("destination"))
		},
		destAdd:      func(imageio.CGImageDestinationRef, cg.CGImageRef, cf.CFDictionaryRef) { step("add") },
		destFinalize: func(imageio.CGImageDestinationRef) bool { return !step("finalize") },
		width: func(i cg.CGImageRef) uintptr {
			if s.images[i] == 1 {
				return 1200
			}
			return 1024
		}, height: func(i cg.CGImageRef) uintptr {
			if s.images[i] == 1 {
				return 900
			}
			return 768
		},
		bits: func(cg.CGImageRef) uintptr { return 8 }, pixelBits: func(cg.CGImageRef) uintptr { return 32 }, info: func(cg.CGImageRef) cg.CGBitmapInfo { return 3 }, alpha: func(cg.CGImageRef) cg.CGImageAlphaInfo { return cg.KCGImageAlphaLast },
		space: func(cg.CGImageRef) cg.CGColorSpaceRef { return 99 }, model: func(cg.CGColorSpaceRef) cg.CGColorSpaceModel { return cg.KCGColorSpaceModelRGB },
		icc: func(cg.CGColorSpaceRef) cf.CFDataRef { return cf.CFDataRef(acquire("icc")) },
		bitmap: func(_ unsafe.Pointer, w, h, bits, row uintptr, _ cg.CGColorSpaceRef, info cg.CGBitmapInfo) cg.CGContextRef {
			if w != 1024 || h != 768 || bits != 8 || row != 4096 || info != 1 {
				t.Errorf("bitmap %d %d %d %d %d", w, h, bits, row, info)
			}
			return cg.CGContextRef(acquire("bitmap"))
		},
		quality: func(cg.CGContextRef, cg.CGInterpolationQuality) { step("quality") },
		draw: func(_ cg.CGContextRef, r cf.CGRect, _ cg.CGImageRef) {
			if r.Size.Width != 1024 || r.Size.Height != 768 {
				t.Errorf("rect %+v", r)
			}
			step("draw")
		},
		bitmapImage:    func(cg.CGContextRef) cg.CGImageRef { return cg.CGImageRef(acquire("scaled")) },
		contextRelease: func(h cg.CGContextRef) { release(uintptr(h)) }, imageRelease: func(h cg.CGImageRef) { release(uintptr(h)) },
	}
	return s
}

func TestResizeNativeFailureCleanup(t *testing.T) {
	for _, stage := range []string{"data#1", "source#1", "image#1", "bitmap#1", "scaled#1", "mutable#1", "string#1", "destination#1", "finalize#1", "length#1", "pointer#1", "data#2", "source#2", "image#2", "icc#1", "icc#2", "equal#1", "equal#2"} {
		t.Run(stage, func(t *testing.T) {
			s := newResizeFake(t)
			s.fail = stage
			out, err := s.f.resize(context.Background(), []byte{1}, 1200, 900, 1024, 768)
			if out != nil || ErrorCode(err) != "image_unavailable" {
				t.Fatalf("output=%d err=%v", len(out), err)
			}
			if len(s.live) != 0 {
				t.Fatalf("leaked %v", s.live)
			}
		})
	}
}
func TestResizeNativeCancellation(t *testing.T) {
	for _, stage := range []string{"data#1", "source#1", "image#1", "bitmap#1", "quality#1", "draw#1", "scaled#1", "mutable#1", "string#1", "destination#1", "add#1", "finalize#1", "length#1", "pointer#1", "data#2", "source#2", "image#2", "icc#1", "icc#2", "equal#1", "equal#2"} {
		t.Run(stage, func(t *testing.T) {
			s := newResizeFake(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.cancelAt, s.cancel = stage, cancel
			out, err := s.f.resize(ctx, []byte{1}, 1200, 900, 1024, 768)
			if out != nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("output=%d err=%v calls=%v", len(out), err, s.calls)
			}
			if len(s.live) != 0 {
				t.Fatalf("leaked %v", s.live)
			}
			if stage == "quality#1" && s.counts["draw"] != 0 {
				t.Fatal("drew after cancellation")
			}
			if stage == "equal#1" && s.counts["equal"] != 1 {
				t.Fatal("second equality after cancellation")
			}
		})
	}
	t.Run("cancellation with failure", func(t *testing.T) {
		s := newResizeFake(t)
		ctx, cancel := context.WithCancel(context.Background())
		s.cancelAt, s.fail, s.cancel = "finalize#1", "finalize#1", cancel
		_, err := s.f.resize(ctx, []byte{1}, 1200, 900, 1024, 768)
		if !errors.Is(err, context.Canceled) || len(s.live) != 0 {
			t.Fatalf("err=%v live=%v", err, s.live)
		}
	})
}

func TestResizeRejectsLayouts(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*resizeFunctions)
	}{
		{"no space", func(f *resizeFunctions) { f.space = func(cg.CGImageRef) cg.CGColorSpaceRef { return 0 } }},
		{"gray model", func(f *resizeFunctions) {
			f.model = func(cg.CGColorSpaceRef) cg.CGColorSpaceModel { return cg.KCGColorSpaceModelMonochrome }
		}},
		{"float flags", func(f *resizeFunctions) {
			f.info = func(cg.CGImageRef) cg.CGBitmapInfo { return 3 | cg.CGBitmapInfo(cg.KCGBitmapFloatComponents) }
		}},
		{"alpha first", func(f *resizeFunctions) {
			f.info = func(cg.CGImageRef) cg.CGBitmapInfo { return 4 }
			f.alpha = func(cg.CGImageRef) cg.CGImageAlphaInfo { return cg.KCGImageAlphaFirst }
		}},
		{"unknown depth", func(f *resizeFunctions) { f.bits = func(cg.CGImageRef) uintptr { return 32 } }},
		{"unknown pixel layout", func(f *resizeFunctions) { f.pixelBits = func(cg.CGImageRef) uintptr { return 24 } }},
		{"unknown byte order", func(f *resizeFunctions) {
			f.info = func(cg.CGImageRef) cg.CGBitmapInfo { return 3 | cg.CGBitmapInfo(cg.KCGBitmapByteOrder32Big) }
		}},
		{"source dimensions", func(f *resizeFunctions) { f.width = func(cg.CGImageRef) uintptr { return 7 } }},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newResizeFake(t)
			test.change(&s.f)
			_, err := s.f.resize(context.Background(), []byte{1}, 1200, 900, 1024, 768)
			if ErrorCode(err) != "image_unavailable" || s.counts["bitmap"] != 0 || len(s.live) != 0 {
				t.Fatalf("err=%v bitmap=%d live=%v", err, s.counts["bitmap"], s.live)
			}
		})
	}
}

// The extra bindings are for deliberate synthetic fixture creation, not scaler
// policy. Fixture creation assigns the named profile; resizing preserves it.
type resizeFixtureFunctions struct {
	colorSpace func(cf.CFStringRef) cg.CGColorSpaceRef
	provider   func(cg.CGImageRef) cg.CGDataProviderRef
	row        func(cg.CGImageRef) uintptr
	create     func(uintptr, uintptr, uintptr, uintptr, uintptr, cg.CGColorSpaceRef, cg.CGBitmapInfo, cg.CGDataProviderRef, *float64, bool, cg.CGColorRenderingIntent) cg.CGImageRef
}

func resizeNativeFixture(t *testing.T, f *resizeFunctions, profile string, bits int, rgba bool, pattern bool) []byte {
	t.Helper()
	const w, h = 1200, 900
	raster := image.NewNRGBA64(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			q := (y/(h/2))*2 + x/(w/2)
			colors := [][3]uint16{{220 * 257, 30 * 257, 40 * 257}, {20 * 257, 200 * 257, 40 * 257}, {20 * 257, 30 * 257, 180 * 257}, {170 * 257, 130 * 257, 90 * 257}}
			c := colors[q]
			a := uint16(65535)
			if rgba {
				a = 128 * 257
			}
			if pattern {
				if x < 403+y/7 {
					c[0] = 0
				} else {
					c[0] = 65535
				}
				c[1] = uint16((x*157 + y*98) * 257 / (w + h - 2))
				if (x/3+2*(y/5))%3 == 0 {
					c[2] = 65535
				} else {
					c[2] = 0
				}
			}
			raster.SetNRGBA64(x, y, color.NRGBA64{R: c[0], G: c[1], B: c[2], A: a})
		}
	}
	var input image.Image = raster
	if bits == 8 {
		r8 := image.NewNRGBA(raster.Bounds())
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r8.Set(x, y, raster.At(x, y))
			}
		}
		input = r8
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, input); err != nil {
		t.Fatal(err)
	}
	decoded, err := f.decode(context.Background(), buffer.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer f.imageRelease(decoded)
	handle, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	var extra resizeFixtureFunctions
	loader := resizeLoader{symbol: purego.Dlsym, register: purego.RegisterFunc}
	for _, b := range []struct {
		name   string
		target any
	}{{"CGColorSpaceCreateWithName", &extra.colorSpace}, {"CGImageGetDataProvider", &extra.provider}, {"CGImageGetBytesPerRow", &extra.row}, {"CGImageCreate", &extra.create}} {
		if err := bindResizeFunction(loader, handle, b.name, b.target); err != nil {
			t.Fatal(err)
		}
	}
	name := cg.KCGColorSpaceSRGB
	if profile == "DisplayP3" {
		name = cg.KCGColorSpaceDisplayP3
	}
	if name == "" {
		t.Fatal("missing fixture color space name")
	}
	text := []byte(name)
	str := f.stringCreate(0, unsafe.SliceData(text), len(text), uint32(cf.KCFStringEncodingUTF8), false)
	runtime.KeepAlive(text)
	if str == 0 {
		t.Fatal("fixture profile name")
	}
	defer f.release(uintptr(str))
	space := extra.colorSpace(str)
	if space == 0 {
		t.Fatal("fixture profile")
	}
	defer f.release(uintptr(space))
	fixture := extra.create(w, h, f.bits(decoded), f.pixelBits(decoded), extra.row(decoded), space, f.info(decoded), extra.provider(decoded), nil, false, cg.KCGRenderingIntentDefault)
	if fixture == 0 {
		t.Fatal("fixture image")
	}
	defer f.imageRelease(fixture)
	return resizeEncodeFixture(t, f, fixture)
}
func resizeEncodeFixture(t *testing.T, f *resizeFunctions, image cg.CGImageRef) []byte {
	t.Helper()
	data := f.dataMutable(0, 0)
	if data == 0 {
		t.Fatal("fixture data")
	}
	defer f.release(uintptr(data))
	text := []byte("public.png")
	str := f.stringCreate(0, unsafe.SliceData(text), len(text), uint32(cf.KCFStringEncodingUTF8), false)
	runtime.KeepAlive(text)
	if str == 0 {
		t.Fatal("fixture type")
	}
	defer f.release(uintptr(str))
	dest := f.destCreate(data, str, 1, 0)
	if dest == 0 {
		t.Fatal("fixture destination")
	}
	defer f.release(uintptr(dest))
	f.destAdd(dest, image, 0)
	if !f.destFinalize(dest) {
		t.Fatal("fixture finalize")
	}
	out, err := f.copyData(cf.CFDataRef(data))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestResizeNativeImages(t *testing.T) {
	f, err := loadResizeFunctions()
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"sRGB", "DisplayP3"} {
		for _, bits := range []int{8, 16} {
			for _, rgba := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/RGBA=%t", profile, bits, rgba), func(t *testing.T) {
					input := resizeNativeFixture(t, f, profile, bits, rgba, false)
					sourceInfo := resizeTestMetadata(input, 1200, 900)
					out, info, err := resizeCapturePNG(context.Background(), input, sourceInfo)
					if err != nil {
						t.Fatal(err)
					}
					if info.Width != 1024 || info.Height != 768 || info.ImageID == sourceInfo.ImageID || sourceInfo.Width != 1200 || sourceInfo.Displays[0].ID != 1 {
						t.Fatalf("metadata=%+v source=%+v", info, sourceInfo)
					}
					source, err := png.Decode(bytes.NewReader(input))
					if err != nil {
						t.Fatal(err)
					}
					result, err := png.Decode(bytes.NewReader(out))
					if err != nil {
						t.Fatal(err)
					}
					for _, p := range [][4]int{{0, 0, 0, 0}, {1199, 0, 1023, 0}, {0, 899, 0, 767}, {1199, 899, 1023, 767}} {
						a, b, c, d := source.At(p[0], p[1]).RGBA()
						e, f, g, h := result.At(p[2], p[3]).RGBA()
						// Straight-alpha input is explicitly premultiplied for drawing.
						// Allow one destination component unit of that rounding,
						// while opaque RGB and alpha remain exact.
						tolerance := uint32(0)
						if rgba {
							tolerance = 1
							if bits == 8 {
								tolerance = 257
							}
						}
						difference := func(x, y uint32) uint32 {
							if x > y {
								return x - y
							}
							return y - x
						}
						if difference(a, e) > tolerance || difference(b, f) > tolerance || difference(c, g) > tolerance || d != h {
							t.Fatalf("corner%v source=%v output=%v", p, source.At(p[0], p[1]), result.At(p[2], p[3]))
						}
					}
					if !rgba {
						for y := 0; y < 768; y++ {
							for x := 0; x < 1024; x++ {
								_, _, _, alpha := result.At(x, y).RGBA()
								if alpha != 65535 {
									t.Fatalf("alpha(%d,%d)=%d", x, y, alpha)
								}
							}
						}
					}
					if out[24] != byte(bits) {
						t.Fatalf("PNG depth=%d want%d", out[24], bits)
					}
				})
			}
		}
	}
}
func TestResizeNativeInterpolation(t *testing.T) {
	f, err := loadResizeFunctions()
	if err != nil {
		t.Fatal(err)
	}
	input := resizeNativeFixture(t, f, "sRGB", 8, false, true)
	info := resizeTestMetadata(input, 1200, 900)
	high, _, err := resizeCapturePNG(context.Background(), input, info)
	if err != nil {
		t.Fatal(err)
	}
	nearestFunctions := *f
	nearestFunctions.quality = func(c cg.CGContextRef, _ cg.CGInterpolationQuality) { f.quality(c, cg.KCGInterpolationNone) }
	nearest, _, err := resizeCapturePNGWith(context.Background(), input, info, func() (*resizeFunctions, error) { return &nearestFunctions, nil })
	if err != nil {
		t.Fatal(err)
	}
	a, err := png.Decode(bytes.NewReader(high))
	if err != nil {
		t.Fatal(err)
	}
	b, err := png.Decode(bytes.NewReader(nearest))
	if err != nil {
		t.Fatal(err)
	}
	different, redIntermediate, gradientDifferent := 0, 0, 0
	for y := 0; y < 768; y++ {
		for x := 0; x < 1024; x++ {
			ar, ag, ab, aa := a.At(x, y).RGBA()
			br, bg, bb, ba := b.At(x, y).RGBA()
			if br != 0 && br != 65535 {
				t.Fatalf("nearest interpolated red=%d", br)
			}
			if ar > 0 && ar < 65535 {
				redIntermediate++
			}
			if ag != bg {
				gradientDifferent++
			}
			if ar != br || ag != bg || ab != bb || aa != ba {
				different++
			}
		}
	}
	if different == 0 || redIntermediate == 0 || gradientDifferent == 0 {
		t.Fatalf("different=%d intermediate=%d gradient=%d", different, redIntermediate, gradientDifferent)
	}
	t.Logf("High versus nearest: %d different pixels, %d intermediate edge pixels, %d differing gradient samples", different, redIntermediate, gradientDifferent)
}

func TestResizeLoadError(t *testing.T) {
	input := resizeTestPNG(t, 1200, 900, false)
	info := resizeTestMetadata(input, 1200, 900)
	_, _, err := resizeCapturePNGWith(context.Background(), input, info, func() (*resizeFunctions, error) { return nil, errors.New("missing symbol") })
	if ErrorCode(err) != "image_unavailable" || !strings.Contains(err.Error(), "missing symbol") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, _, err = resizeCapturePNGWith(ctx, input, info, func() (*resizeFunctions, error) { cancel(); return nil, errors.New("missing symbol") })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestResizeOutputDataBounds(t *testing.T) {
	for _, test := range []struct {
		name string
		size int
		code string
	}{
		{"negative", -1, "image_unavailable"}, {"zero", 0, "image_unavailable"}, {"large", 32<<20 + 1, "resource_limit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newResizeFake(t)
			s.f.dataLength = func(cf.CFDataRef) cf.CFIndex { return test.size }
			_, err := s.f.copyData(1)
			if ErrorCode(err) != test.code || s.counts["pointer"] != 0 {
				t.Fatalf("err=%v pointer calls=%d", err, s.counts["pointer"])
			}
		})
	}
}
func TestResizeNativeProfileMismatch(t *testing.T) {
	f, err := loadResizeFunctions()
	if err != nil {
		t.Fatal(err)
	}
	srgb := resizeNativeFixture(t, f, "sRGB", 8, false, false)
	p3 := resizeNativeFixture(t, f, "DisplayP3", 8, false, false)
	other, err := f.decode(context.Background(), p3)
	if err != nil {
		t.Fatal(err)
	}
	defer f.imageRelease(other)
	source, err := f.decode(context.Background(), srgb)
	if err != nil {
		t.Fatal(err)
	}
	defer f.imageRelease(source)
	if f.equal(uintptr(f.space(source)), uintptr(f.space(other))) {
		t.Fatal("distinct native color spaces compare equal")
	}
	mismatch := *f
	profiles := 0
	mismatch.icc = func(space cg.CGColorSpaceRef) cf.CFDataRef {
		profiles++
		if profiles == 2 {
			return f.icc(f.space(other))
		}
		return f.icc(space)
	}
	out, _, err := resizeCapturePNGWith(context.Background(), srgb, resizeTestMetadata(srgb, 1200, 900), func() (*resizeFunctions, error) { return &mismatch, nil })
	if out != nil || ErrorCode(err) != "image_unavailable" || !strings.Contains(err.Error(), "profile mismatch") {
		t.Fatalf("out=%d err=%v", len(out), err)
	}
}
