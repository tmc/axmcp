package appshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/png"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
	cg "github.com/tmc/apple/coregraphics"
	imageio "github.com/tmc/apple/imageio"
	"github.com/tmc/axmcp/internal/computeruse"
)

// These limits admit one scaler phase, not the entire capture's memory usage.
const resizePixelLimit = 16_000_000

type resizeFunctions struct {
	dataCreate     func(cf.CFAllocatorRef, *byte, cf.CFIndex) cf.CFDataRef
	dataMutable    func(cf.CFAllocatorRef, cf.CFIndex) cf.CFMutableDataRef
	dataLength     func(cf.CFDataRef) cf.CFIndex
	dataPointer    func(cf.CFDataRef) *byte
	release        func(uintptr)
	equal          func(uintptr, uintptr) bool
	stringCreate   func(cf.CFAllocatorRef, *byte, cf.CFIndex, cf.CFStringEncoding, bool) cf.CFStringRef
	sourceCreate   func(cf.CFDataRef, cf.CFDictionaryRef) imageio.CGImageSourceRef
	sourceImage    func(imageio.CGImageSourceRef, uintptr, cf.CFDictionaryRef) cg.CGImageRef
	destCreate     func(cf.CFMutableDataRef, cf.CFStringRef, uintptr, cf.CFDictionaryRef) imageio.CGImageDestinationRef
	destAdd        func(imageio.CGImageDestinationRef, cg.CGImageRef, cf.CFDictionaryRef)
	destFinalize   func(imageio.CGImageDestinationRef) bool
	width          func(cg.CGImageRef) uintptr
	height         func(cg.CGImageRef) uintptr
	bits           func(cg.CGImageRef) uintptr
	pixelBits      func(cg.CGImageRef) uintptr
	info           func(cg.CGImageRef) cg.CGBitmapInfo
	alpha          func(cg.CGImageRef) cg.CGImageAlphaInfo
	space          func(cg.CGImageRef) cg.CGColorSpaceRef
	model          func(cg.CGColorSpaceRef) cg.CGColorSpaceModel
	icc            func(cg.CGColorSpaceRef) cf.CFDataRef
	bitmap         func(unsafe.Pointer, uintptr, uintptr, uintptr, uintptr, cg.CGColorSpaceRef, cg.CGBitmapInfo) cg.CGContextRef
	quality        func(cg.CGContextRef, cg.CGInterpolationQuality)
	draw           func(cg.CGContextRef, cf.CGRect, cg.CGImageRef)
	bitmapImage    func(cg.CGContextRef) cg.CGImageRef
	contextRelease func(cg.CGContextRef)
	imageRelease   func(cg.CGImageRef)
}

type resizeLoader struct {
	open     func(string, int) (uintptr, error)
	symbol   func(uintptr, string) (uintptr, error)
	register func(any, uintptr)
	close    func(uintptr) error
}

var loadResizeFunctions = sync.OnceValues(func() (*resizeFunctions, error) {
	return openResizeFunctions(resizeLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openResizeFunctions(loader resizeLoader) (_ *resizeFunctions, err error) {
	f := new(resizeFunctions)
	var handles []uintptr
	defer func() {
		if err != nil {
			for i := len(handles) - 1; i >= 0; i-- {
				_ = loader.close(handles[i])
			}
		}
	}()
	groups := []struct {
		name     string
		bindings []struct {
			name string
			fn   any
		}
	}{
		{"CoreFoundation", []struct {
			name string
			fn   any
		}{
			{"CFDataCreate", &f.dataCreate}, {"CFDataCreateMutable", &f.dataMutable}, {"CFDataGetLength", &f.dataLength}, {"CFDataGetBytePtr", &f.dataPointer}, {"CFRelease", &f.release}, {"CFEqual", &f.equal}, {"CFStringCreateWithBytes", &f.stringCreate},
		}},
		{"ImageIO", []struct {
			name string
			fn   any
		}{
			{"CGImageSourceCreateWithData", &f.sourceCreate}, {"CGImageSourceCreateImageAtIndex", &f.sourceImage}, {"CGImageDestinationCreateWithData", &f.destCreate}, {"CGImageDestinationAddImage", &f.destAdd}, {"CGImageDestinationFinalize", &f.destFinalize},
		}},
		{"CoreGraphics", []struct {
			name string
			fn   any
		}{
			{"CGImageGetWidth", &f.width}, {"CGImageGetHeight", &f.height}, {"CGImageGetBitsPerComponent", &f.bits}, {"CGImageGetBitsPerPixel", &f.pixelBits}, {"CGImageGetBitmapInfo", &f.info}, {"CGImageGetAlphaInfo", &f.alpha}, {"CGImageGetColorSpace", &f.space}, {"CGColorSpaceGetModel", &f.model}, {"CGColorSpaceCopyICCData", &f.icc}, {"CGBitmapContextCreate", &f.bitmap}, {"CGContextSetInterpolationQuality", &f.quality}, {"CGContextDrawImage", &f.draw}, {"CGBitmapContextCreateImage", &f.bitmapImage}, {"CGContextRelease", &f.contextRelease}, {"CGImageRelease", &f.imageRelease},
		}},
	}
	for _, group := range groups {
		path := "/System/Library/Frameworks/" + group.name + ".framework/" + group.name
		h, e := loader.open(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return nil, fmt.Errorf("open %s: %w", group.name, e)
		}
		if h == 0 {
			return nil, fmt.Errorf("open %s: zero handle", group.name)
		}
		handles = append(handles, h)
		for _, binding := range group.bindings {
			if e := bindResizeFunction(loader, h, binding.name, binding.fn); e != nil {
				return nil, e
			}
		}
	}
	// Bound functions and their cleanup operations remain loaded for process lifetime.
	return f, nil
}

func bindResizeFunction(loader resizeLoader, handle uintptr, name string, target any) (err error) {
	symbol, err := loader.symbol(handle, name)
	if err != nil {
		return fmt.Errorf("bind %s: %w", name, err)
	}
	if symbol == 0 {
		return fmt.Errorf("bind %s: zero symbol", name)
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("bind %s: %v", name, p)
		}
	}()
	loader.register(target, symbol)
	return nil
}

func resizeCapturePNG(ctx context.Context, data []byte, info *computeruse.ScreenshotInfo) ([]byte, *computeruse.ScreenshotInfo, error) {
	return resizeCapturePNGWith(ctx, data, info, loadResizeFunctions)
}

func resizeCapturePNGWith(ctx context.Context, data []byte, info *computeruse.ScreenshotInfo, load func() (*resizeFunctions, error)) (output []byte, metadata *computeruse.ScreenshotInfo, err error) {
	defer func() {
		if contextErr := ctx.Err(); contextErr != nil {
			output, metadata, err = nil, nil, contextErr
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(data) > 32<<20 {
		return nil, nil, NewError("resource_limit", errors.New("PNG exceeds 32 MiB"))
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, nil, resizeUnavailable("invalid PNG header")
	}
	width, height, err := captureImageSize(config.Width, config.Height)
	if err != nil {
		return nil, nil, err
	}
	changed := width != config.Width || height != config.Height
	if changed && uint64(config.Width)*uint64(config.Height) > resizePixelLimit {
		return nil, nil, NewError("resource_limit", errors.New("PNG exceeds resize pixel limit"))
	}
	if err := ValidatePNG(data, info); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	copyInfo := *info
	copyInfo.Displays = append([]computeruse.DisplayInfo(nil), info.Displays...)
	if !changed {
		return data, &copyInfo, nil
	}
	// Validated IHDR byte25 is the color type. Decoder expansion is not admission
	// for unqualified grayscale/indexed inputs; only RGB and RGBA were qualified.
	if data[25] != 2 && data[25] != 6 {
		return nil, nil, resizeUnavailable("unsupported PNG color type")
	}
	if data[24] != 8 && data[24] != 16 {
		return nil, nil, resizeUnavailable("unsupported PNG bit depth")
	}
	f, err := load()
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, nil, contextErr
	}
	if err != nil {
		return nil, nil, NewError("image_unavailable", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	output, err = f.resize(ctx, data, uintptr(config.Width), uintptr(config.Height), uintptr(width), uintptr(height))
	if err != nil {
		return nil, nil, err
	}
	hash := sha256.Sum256(output)
	copyInfo.ImageID = fmt.Sprintf("%x", hash)
	copyInfo.Width, copyInfo.Height = width, height
	copyInfo.ScaleX, copyInfo.ScaleY = float64(width)/copyInfo.GlobalRect.Width, float64(height)/copyInfo.GlobalRect.Height
	if err := ValidatePNG(output, &copyInfo); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return output, &copyInfo, nil
}

func resizeUnavailable(message string) error {
	return NewError("image_unavailable", errors.New(message))
}

func (f *resizeFunctions) makeData(data []byte) cf.CFDataRef {
	ref := f.dataCreate(0, unsafe.SliceData(data), len(data))
	runtime.KeepAlive(data)
	return ref
}

func (f *resizeFunctions) decode(ctx context.Context, data []byte) (cg.CGImageRef, error) {
	ref := f.makeData(data)
	if ref == 0 {
		return 0, resizeUnavailable("create image data")
	}
	defer f.release(uintptr(ref))
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	source := f.sourceCreate(ref, 0)
	if source == 0 {
		return 0, resizeUnavailable("create image source")
	}
	defer f.release(uintptr(source))
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	image := f.sourceImage(source, 0, 0)
	if image == 0 {
		return 0, resizeUnavailable("decode image")
	}
	if err := ctx.Err(); err != nil {
		f.imageRelease(image)
		return 0, err
	}
	return image, nil
}

func (f *resizeFunctions) layout(image cg.CGImageRef) (cg.CGBitmapInfo, error) {
	space := f.space(image)
	if space == 0 || f.model(space) != cg.KCGColorSpaceModelRGB {
		return 0, resizeUnavailable("unsupported image color space")
	}
	bits, pixels, info, alpha := f.bits(image), f.pixelBits(image), f.info(image), f.alpha(image)
	// Admit only the integer layouts exercised through ImageIO on RGB/RGBA PNGs.
	// Normalize straight/no alpha to a supported premultiplied destination; never
	// change its decoded source color space or component depth.
	order := info & cg.CGBitmapInfo(cg.KCGBitmapByteOrderMask)
	if info != order|cg.CGBitmapInfo(alpha) {
		return 0, resizeUnavailable("unsupported bitmap flags")
	}
	if bits == 8 && order == 0 && pixels == 32 {
		switch alpha {
		case cg.KCGImageAlphaNoneSkipLast, cg.KCGImageAlphaPremultipliedLast:
			return info, nil
		case cg.KCGImageAlphaLast:
			return (info &^ cg.CGBitmapInfo(cg.KCGBitmapAlphaInfoMask)) | cg.CGBitmapInfo(cg.KCGImageAlphaPremultipliedLast), nil
		}
	}
	if bits == 16 && order == cg.CGBitmapInfo(cg.KCGBitmapByteOrder16Host) {
		if (pixels == 64 && (alpha == cg.KCGImageAlphaLast || alpha == cg.KCGImageAlphaPremultipliedLast)) || (pixels == 48 && alpha == cg.KCGImageAlphaNone) {
			return order | cg.CGBitmapInfo(cg.KCGImageAlphaPremultipliedLast), nil
		}
	}
	return 0, resizeUnavailable("unsupported image bitmap layout")
}

func (f *resizeFunctions) copyData(ref cf.CFDataRef) ([]byte, error) {
	size := f.dataLength(ref)
	if size > 32<<20 {
		return nil, NewError("resource_limit", errors.New("encoded PNG exceeds 32 MiB"))
	}
	if size <= 0 {
		return nil, resizeUnavailable("invalid image data length")
	}
	pointer := f.dataPointer(ref)
	if pointer == nil {
		return nil, resizeUnavailable("missing image data bytes")
	}
	return bytes.Clone(unsafe.Slice(pointer, size)), nil
}

func (f *resizeFunctions) resize(ctx context.Context, data []byte, sourceWidth, sourceHeight, width, height uintptr) (output []byte, err error) {
	defer func() {
		if contextErr := ctx.Err(); contextErr != nil {
			output, err = nil, contextErr
		}
	}()
	image, err := f.decode(ctx, data)
	if err != nil {
		return nil, err
	}
	defer f.imageRelease(image)
	if f.width(image) != sourceWidth || f.height(image) != sourceHeight {
		return nil, resizeUnavailable("decoded image dimensions mismatch")
	}
	info, err := f.layout(image)
	if err != nil {
		return nil, err
	}
	bits, space := f.bits(image), f.space(image)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Bounds were admitted as16M source pixels and at most1024x768 output pixels.
	// The output row multiplication is nevertheless checked independently.
	if width > ^uintptr(0)/(4*(bits/8)) {
		return nil, NewError("resource_limit", errors.New("bitmap row overflow"))
	}
	stride := width * 4 * (bits / 8)
	context := f.bitmap(nil, width, height, bits, stride, space, info)
	if context == 0 {
		return nil, resizeUnavailable("create scaled bitmap")
	}
	defer f.contextRelease(context)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.quality(context, cg.KCGInterpolationHigh)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.draw(context, cf.CGRect{Size: cf.CGSize{Width: float64(width), Height: float64(height)}}, image)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resized := f.bitmapImage(context)
	if resized == 0 {
		return nil, resizeUnavailable("create scaled image")
	}
	defer f.imageRelease(resized)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	mutable := f.dataMutable(0, 0)
	if mutable == 0 {
		return nil, resizeUnavailable("create PNG data")
	}
	defer f.release(uintptr(mutable))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	text := []byte("public.png")
	kind := f.stringCreate(0, unsafe.SliceData(text), len(text), uint32(cf.KCFStringEncodingUTF8), false)
	runtime.KeepAlive(text)
	if kind == 0 {
		return nil, resizeUnavailable("create PNG type")
	}
	defer f.release(uintptr(kind))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	destination := f.destCreate(mutable, kind, 1, 0)
	if destination == 0 {
		return nil, resizeUnavailable("create PNG destination")
	}
	defer f.release(uintptr(destination))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.destAdd(destination, resized, 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !f.destFinalize(destination) {
		return nil, resizeUnavailable("encode scaled PNG")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	output, err = f.copyData(cf.CFDataRef(mutable))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := f.decode(ctx, output)
	if err != nil {
		return nil, err
	}
	defer f.imageRelease(result)
	if f.width(result) != width || f.height(result) != height || f.bits(result) != bits {
		return nil, resizeUnavailable("scaled image dimensions or depth mismatch")
	}
	if _, err := f.layout(result); err != nil {
		return nil, err
	}
	sourceAlpha, outputAlpha := f.alpha(image), f.alpha(result)
	if (sourceAlpha == cg.KCGImageAlphaLast || sourceAlpha == cg.KCGImageAlphaPremultipliedLast) && outputAlpha != cg.KCGImageAlphaLast && outputAlpha != cg.KCGImageAlphaPremultipliedLast {
		return nil, resizeUnavailable("scaled image alpha mismatch")
	}
	before := f.icc(space)
	if before == 0 {
		return nil, resizeUnavailable("missing source image profile")
	}
	defer f.release(uintptr(before))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	after := f.icc(f.space(result))
	if after == 0 {
		return nil, resizeUnavailable("missing scaled image profile")
	}
	defer f.release(uintptr(after))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	profileEqual := f.equal(uintptr(before), uintptr(after))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !profileEqual {
		return nil, resizeUnavailable("scaled image profile mismatch")
	}
	spaceEqual := f.equal(uintptr(space), uintptr(f.space(result)))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !spaceEqual {
		return nil, resizeUnavailable("scaled image color space mismatch")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return output, nil
}
