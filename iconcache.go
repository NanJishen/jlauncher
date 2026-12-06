package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 图标磁盘缓存。
//
// 向系统提取软件图标比较慢（还可能访问网络盘），所以提取过的图标以 PNG 形式存在用户缓存目录
// （Windows：%LOCALAPPDATA%\jlauncher\icons），之后启动直接读文件：
//   - 命中缓存：在第一次绘制时同步读取并解码，第一帧就是图标，没有先显示占位再“刷新”的过程；
//   - 不访问网络盘，也不调用系统图标接口，启动期几乎没有额外开销；
//   - 启动几秒后在后台比对源文件的修改时间和大小，软件升级换了图标就自动重新提取；
//   - 源文件取不到信息（目录、shell:AppsFolder 的 UWP 应用、网络盘离线）时沿用缓存；
//   - 配置里已经没有的图标，其缓存文件会被清理。
// 想强制全部重新提取：托盘右键“刷新图标缓存”，或删除上面的缓存目录。

// iconCacheVersion 缓存格式或取图逻辑变化时加 1，旧缓存自然作废。
const iconCacheVersion = 1

type cacheMeta struct {
	Mod  int64 `json:"mod"`  // 源文件修改时间（UnixNano）；0 表示不做过期检查
	Size int64 `json:"size"` // 源文件大小
}

type iconCache struct {
	dir string
	px  int // 图标像素尺寸，随显示缩放变化；不同尺寸互不覆盖

	mu    sync.Mutex
	index map[string]cacheMeta
	timer *time.Timer
}

// newIconCache 创建缓存；取不到缓存目录或无法创建时返回 nil（调用方照常工作，只是不缓存）。
func newIconCache(px int) *iconCache {
	base, err := os.UserCacheDir()
	if err != nil {
		return nil
	}
	dir := filepath.Join(base, "jlauncher", "icons")
	if os.MkdirAll(dir, 0o755) != nil {
		return nil
	}
	c := &iconCache{dir: dir, px: px, index: map[string]cacheMeta{}}
	if b, err := os.ReadFile(filepath.Join(dir, "index.json")); err == nil {
		_ = json.Unmarshal(b, &c.index)
	}
	return c
}

// name 把图标来源（路径）映射成缓存文件名。
func (c *iconCache) name(src string) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("v%d|%d|%s", iconCacheVersion, c.px, strings.ToLower(src))))
	return hex.EncodeToString(sum[:10])
}

// Get 读取缓存的 PNG；没有返回 nil。
func (c *iconCache) Get(src string) []byte {
	b, err := os.ReadFile(filepath.Join(c.dir, c.name(src)+".png"))
	if err != nil || len(b) == 0 {
		return nil
	}
	return b
}

// statSource 取源文件的修改时间和大小。目录、shell: 路径、不存在 / 离线的路径返回 false。
func statSource(src string) (cacheMeta, bool) {
	if isShellPath(src) {
		return cacheMeta{}, false
	}
	fi, err := os.Stat(winPath(src))
	if err != nil || fi.IsDir() { // 目录的修改时间会随内容变化，不能用来判断图标是否变了
		return cacheMeta{}, false
	}
	return cacheMeta{Mod: fi.ModTime().UnixNano(), Size: fi.Size()}, true
}

// Put 写入缓存（先写临时文件再改名，避免留下写了一半的文件）。
func (c *iconCache) Put(src string, png []byte) {
	name := c.name(src)
	tmp := filepath.Join(c.dir, name+".tmp")
	if os.WriteFile(tmp, png, 0o644) != nil {
		return
	}
	if os.Rename(tmp, filepath.Join(c.dir, name+".png")) != nil {
		_ = os.Remove(tmp)
		return
	}
	meta, _ := statSource(src) // 取不到就记零值：以后不做过期检查
	c.mu.Lock()
	c.index[name] = meta
	c.scheduleSaveLocked()
	c.mu.Unlock()
}

// Remove 删除一个缓存项（例如文件损坏）。
func (c *iconCache) Remove(src string) {
	name := c.name(src)
	_ = os.Remove(filepath.Join(c.dir, name+".png"))
	c.mu.Lock()
	delete(c.index, name)
	c.scheduleSaveLocked()
	c.mu.Unlock()
}

// Stale 判断源文件自缓存以来是否改变。
// 取不到源文件信息（离线、目录、shell 路径）一律不算过期，继续使用缓存。
func (c *iconCache) Stale(src string) bool {
	cur, ok := statSource(src)
	if !ok {
		return false
	}
	name := c.name(src)
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.index[name]
	if old == (cacheMeta{}) { // 缓存时没能取到元数据（当时离线）：补记，不重新提取
		c.index[name] = cur
		c.scheduleSaveLocked()
		return false
	}
	return cur != old
}

// Prune 删除不在 keep 里的缓存文件（配置里已不再使用的图标）。
func (c *iconCache) Prune(keep []string) {
	want := make(map[string]bool, len(keep))
	for _, src := range keep {
		want[c.name(src)] = true
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		fn := e.Name()
		switch {
		case strings.HasSuffix(fn, ".tmp"):
			_ = os.Remove(filepath.Join(c.dir, fn))
		case strings.HasSuffix(fn, ".png") && !want[strings.TrimSuffix(fn, ".png")]:
			_ = os.Remove(filepath.Join(c.dir, fn))
		}
	}
	c.mu.Lock()
	for name := range c.index {
		if !want[name] {
			delete(c.index, name)
		}
	}
	c.scheduleSaveLocked()
	c.mu.Unlock()
}

// Clear 清空全部缓存。
func (c *iconCache) Clear() {
	entries, _ := os.ReadDir(c.dir)
	for _, e := range entries {
		_ = os.Remove(filepath.Join(c.dir, e.Name()))
	}
	c.mu.Lock()
	c.index = map[string]cacheMeta{}
	c.mu.Unlock()
}

// scheduleSaveLocked 合并短时间内的多次修改，1 秒后写一次索引。调用时必须已持有 c.mu。
func (c *iconCache) scheduleSaveLocked() {
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(time.Second, c.save)
}

func (c *iconCache) save() {
	c.mu.Lock()
	b, err := json.Marshal(c.index)
	c.mu.Unlock()
	if err != nil {
		return
	}
	tmp := filepath.Join(c.dir, "index.json.tmp")
	if os.WriteFile(tmp, b, 0o644) != nil {
		return
	}
	if os.Rename(tmp, filepath.Join(c.dir, "index.json")) != nil {
		_ = os.Remove(tmp)
	}
}
