package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var pngSig = []byte("\x89PNG\r\n\x1a\n")

// iconKey 是条目图标的来源，也是图标缓存的键：优先用 icon 字段，否则用目标路径。
func iconKey(it *Item) string {
	if it.Icon != "" {
		return it.Icon
	}
	return it.Path
}

// iconPixels 返回 32 DIP 图标在当前主显示器上需要的像素数。
func iconPixels() int {
	scale := float64(mygo.Screen.PrimaryDisplay().ScaleFactor)
	if scale < 1 {
		scale = 1
	}
	return int(math.Ceil(32 * scale))
}

// loadIconPNG 按 icon 字段 -> 目标文件的系统图标 的顺序取得 PNG 字节；失败返回 nil（界面显示首字母占位）。
func loadIconPNG(it *Item, px int) []byte {
	if it.Icon != "" {
		if strings.EqualFold(filepath.Ext(it.Icon), ".ico") {
			if b := icoToPNG(winPath(it.Icon), px); b != nil {
				return b
			}
		}
		if b, err := mygo.Shell.FileIcon(winPath(it.Icon), px); err == nil && len(b) > 0 {
			return b
		}
	}
	if it.Path != "" {
		// 支持 shell:AppsFolder\<AUMID>（UWP）、普通 exe、文件夹、UNC 路径
		if b, err := mygo.Shell.FileIcon(winPath(it.Path), px); err == nil && len(b) > 0 {
			return b
		}
	}
	return nil
}

// walkItems 递归遍历所有条目（含子菜单）。
func walkItems(items []*Item, fn func(*Item)) {
	for _, it := range items {
		if it == nil {
			continue
		}
		fn(it)
		walkItems(it.Items, fn)
	}
}

// ---------------------------------------------------------------
// ICO -> PNG（MyGo 的托盘和 ui.DecodeBitmap 都不直接吃 .ico）
// ---------------------------------------------------------------

type icoEntry struct{ w, h, off, size int }

func betterIco(a, b icoEntry, want int) bool {
	switch {
	case a.w >= want && b.w >= want:
		return a.w < b.w
	case a.w >= want:
		return true
	case b.w >= want:
		return false
	default:
		return a.w > b.w
	}
}

// icoToPNG 选出最接近 want 像素的图像并转成 PNG 字节；格式不支持时返回 nil。
func icoToPNG(path string, want int) []byte {
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 6 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(data[4:]))
	var best *icoEntry
	for i := 0; i < n; i++ {
		p := 6 + i*16
		if p+16 > len(data) {
			break
		}
		e := icoEntry{w: int(data[p]), h: int(data[p+1])}
		if e.w == 0 {
			e.w = 256
		}
		if e.h == 0 {
			e.h = 256
		}
		e.size = int(binary.LittleEndian.Uint32(data[p+8:]))
		e.off = int(binary.LittleEndian.Uint32(data[p+12:]))
		if e.size <= 0 || e.off < 0 || e.off+e.size > len(data) {
			continue
		}
		if best == nil || betterIco(e, *best, want) {
			c := e
			best = &c
		}
	}
	if best == nil {
		return nil
	}
	blob := data[best.off : best.off+best.size]
	if bytes.HasPrefix(blob, pngSig) { // Vista 以后的 ico 常直接内嵌 PNG
		return blob
	}
	img := decodeDIB(blob)
	if img == nil {
		return nil
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}

// decodeDIB 解码 ICO 内的 24/32 位 DIB（带 AND 掩码）。
func decodeDIB(b []byte) image.Image {
	if len(b) < 40 {
		return nil
	}
	hdr := int(binary.LittleEndian.Uint32(b[0:]))
	w := int(int32(binary.LittleEndian.Uint32(b[4:])))
	h2 := int(int32(binary.LittleEndian.Uint32(b[8:])))
	bpp := int(binary.LittleEndian.Uint16(b[14:]))
	comp := binary.LittleEndian.Uint32(b[16:])
	if h2 < 0 {
		h2 = -h2
	}
	h := h2 / 2 // ICO 的高度字段包含 XOR 位图 + AND 掩码
	if w <= 0 || h <= 0 || (bpp != 24 && bpp != 32) || (comp != 0 && comp != 3) {
		return nil
	}
	off := hdr
	if comp == 3 && hdr == 40 {
		off += 12 // BI_BITFIELDS 的三个掩码
	}
	stride := ((w*bpp + 31) / 32) * 4
	maskStride := ((w + 31) / 32) * 4
	maskOff := off + stride*h
	if off+stride*h > len(b) {
		return nil
	}
	hasMask := maskOff+maskStride*h <= len(b)

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for y := 0; y < h; y++ {
		row := off + stride*(h-1-y) // 位图自下而上存储
		for x := 0; x < w; x++ {
			px := row + x*(bpp/8)
			bl, gr, rd := b[px], b[px+1], b[px+2]
			a := uint8(255)
			if bpp == 32 {
				a = b[px+3]
				if a != 0 {
					anyAlpha = true
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{R: rd, G: gr, B: bl, A: a})
		}
	}
	if (bpp == 24 || !anyAlpha) && hasMask {
		for y := 0; y < h; y++ {
			mrow := maskOff + maskStride*(h-1-y)
			for x := 0; x < w; x++ {
				transparent := b[mrow+x/8]&(0x80>>(uint(x)%8)) != 0
				c := img.NRGBAAt(x, y)
				if transparent {
					c.A = 0
				} else {
					c.A = 255
				}
				img.SetNRGBA(x, y, c)
			}
		}
	}
	return img
}

// ---------------------------------------------------------------
// 条目图标的加载与缓存
// ---------------------------------------------------------------

// iconFor 返回条目的图标位图；还没有时返回 nil（界面先显示首字母占位），并在需要时开始加载。
func (a *launcher) iconFor(it *Item) *ui.Bitmap {
	k := iconKey(it)
	if k == "" {
		return nil
	}
	if bm, ok := a.icons[k]; ok {
		return bm
	}
	if a.pending[k] {
		return nil
	}

	// 1. 磁盘缓存命中：在第一次绘制时同步读取并解码（几 KB 的文件，耗时可以忽略），
	//    第一帧就是图标，不会先显示首字母占位再“刷新”出图标。
	if a.iconCache != nil {
		if raw := a.iconCache.Get(k); raw != nil {
			if bm := decodeIcon(raw); bm != nil {
				a.icons[k] = bm
				return bm
			}
			a.iconCache.Remove(k) // 文件损坏：删掉，下面重新提取
		}
	}

	// 2. 未命中：后台向系统取图标（可能访问网络盘），取到后写入缓存
	a.pending[k] = true
	go func() {
		raw := loadIconPNG(it, a.iconPx)
		if len(raw) > 0 && a.iconCache != nil {
			a.iconCache.Put(k, raw)
		}
		a.panel.Update(func() {
			a.icons[k] = decodeIcon(raw) // 取不到（nil）也记下来，避免反复重试
			delete(a.pending, k)
		})
	}()
	return nil
}

// decodeIcon 把 PNG 字节解码成位图；失败返回 nil。
func decodeIcon(raw []byte) *ui.Bitmap {
	if len(raw) == 0 {
		return nil
	}
	bm, err := ui.DecodeBitmap(raw)
	if err != nil {
		return nil
	}
	return bm
}

// validateIcons 启动几秒后在后台检查缓存是否过期：源文件（exe / ico）的修改时间或大小变了，
// 就重新提取并替换；同时清理配置里已不再使用的缓存文件。
func (a *launcher) validateIcons() {
	time.Sleep(5 * time.Second) // 等启动阶段结束，不和第一次显示抢资源
	seen := map[string]*Item{}
	for _, cat := range a.cfg.Categories {
		walkItems(cat.Items, func(it *Item) {
			if k := iconKey(it); k != "" {
				if _, ok := seen[k]; !ok {
					seen[k] = it
				}
			}
		})
	}
	keep := make([]string, 0, len(seen))
	for k, it := range seen {
		keep = append(keep, k)
		if !a.iconCache.Stale(k) {
			continue
		}
		raw := loadIconPNG(it, a.iconPx)
		if len(raw) == 0 {
			continue
		}
		a.iconCache.Put(k, raw)
		a.panel.Update(func() {
			if _, shown := a.icons[k]; !shown { // 还没用到的，下次绘制时自然读到新缓存
				return
			}
			if bm := decodeIcon(raw); bm != nil {
				a.icons[k] = bm
			}
		})
	}
	a.iconCache.Prune(keep)
}

// refreshIcons 清空磁盘缓存和内存里的位图，图标会在下次绘制时重新提取（托盘菜单“刷新”）。
func (a *launcher) refreshIcons() {
	if a.iconCache != nil {
		a.iconCache.Clear()
	}
	a.icons = map[string]*ui.Bitmap{}
	a.pending = map[string]bool{}
}

// parseCategoryIcon 解析分类的 SVG 图标，返回绘制函数；SVG 无效返回 nil（该分类退回显示文字）。
func parseCategoryIcon(src string) (draw func(*ui.Context)) {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	defer func() {
		if recover() != nil { // MustParseSVG 遇到无效的 SVG 会 panic
			draw = nil
		}
	}()
	svg := ui.MustParseSVG([]byte(src))
	return func(c *ui.Context) {
		ui.Icon(c, svg).Size(18, 18).TextColor(tabIconColor)
	}
}

// loadCategoryIcons 解析配置里每个分类的 SVG 图标。解析失败时该分类退回显示文字。
func (a *launcher) loadCategoryIcons() {
	a.catIcons = map[*Category]func(*ui.Context){}
	for _, cat := range a.cfg.Categories {
		a.loadCategoryIcon(cat)
	}
}

// loadCategoryIcon 重新解析一个分类的图标（改图标后用）；没有图标或无效时清掉旧的。
func (a *launcher) loadCategoryIcon(cat *Category) {
	if draw := parseCategoryIcon(cat.Icon); draw != nil {
		a.catIcons[cat] = draw
	} else {
		delete(a.catIcons, cat)
	}
}

// iconView 画 32×32 图标；没有图标时用名称首字符做圆角占位。
func (a *launcher) iconView(c *ui.Context, it *Item) {
	if bm := a.iconFor(it); bm != nil {
		ui.Image(c, bm).Size(32, 32).Fit(ui.Contain)
		return
	}
	glyph := "?"
	if r := []rune(it.Name); len(r) > 0 {
		glyph = string(r[:1])
	}
	ui.Box(c).Size(32, 32).Center().Radius(9).Background(colGlyphBG).Children(func() {
		ui.Text(c, glyph).FontSize(16).Bold().TextColor(colGlyphText)
	})
}
