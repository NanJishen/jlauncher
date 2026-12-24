package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

// moveRec 记录一次“交换两个条目位置”：发生在哪个列表里、交换的是哪两个序号。
// 序号都是读取配置后（去掉 null 项之后）的序号；FromName / ToName 用来在写回文件前确认
// 磁盘上的配置还是原来的样子（期间被手动改过就不写，避免写乱）。
type moveRec struct {
	Cat      int    // 分类序号
	Menu     int    // 子菜单条目在分类里的序号；-1 表示交换发生在分类自己的条目之间
	From, To int    // 交换的两个条目的序号
	FromName string // 交换前 From 位置的条目名称
	ToName   string // 交换前 To 位置的条目名称
}

var errConfigChanged = errors.New("配置文件在运行期间被修改过，与当前界面不一致；请重启启动器后再操作")

// editRoot 读取配置文件，交给 fn 修改根对象，再写回。
//
// 只改动 fn 动到的部分：其余内容原样保留（字段顺序、路径写法、%环境变量% 都不动），
// 不会把读取时展开过的路径写回去。文件会按 2 空格重新缩进；
// 路径里单个的 \ 会按标准 JSON 写成 \\（读取时两种写法等价）。
func editRoot(path string, fn func(root *jsonObj) error) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	data = fixBackslashes(data) // 与读取时相同的预处理，否则路径里单个的 \ 无法解析

	root, err := parseObj(data)
	if err != nil {
		return fmt.Errorf("解析配置文件失败：%v", err)
	}
	if err := fn(root); err != nil {
		return err
	}

	var out bytes.Buffer
	if err := json.Indent(&out, root.marshal(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return writeFileAtomic(path, out.Bytes())
}

// editCategories 修改 categories 数组（元素是原始 JSON，null 项也在里面）。
func editCategories(path string, fn func(cats []json.RawMessage) ([]json.RawMessage, error)) error {
	return editRoot(path, func(root *jsonObj) error {
		cats, err := parseArr(root.vals["categories"])
		if err != nil {
			return fmt.Errorf("解析 categories 失败：%v", err)
		}
		if cats, err = fn(cats); err != nil {
			return err
		}
		root.set("categories", joinArr(cats))
		return nil
	})
}

// editItems 找到“分类 cat 里的条目列表”（menu >= 0 时是其中第 menu 个子菜单的子项列表），
// 交给 fn 修改。cat、menu 都是读取配置后（去掉 null 项之后）的序号。
func editItems(path string, cat, menu int, fn func(items []json.RawMessage) ([]json.RawMessage, error)) error {
	return editCategories(path, func(cats []json.RawMessage) ([]json.RawMessage, error) {
		ci := nthNonNull(cats, cat)
		if ci < 0 {
			return nil, errConfigChanged
		}
		catObj, err := parseObj(cats[ci])
		if err != nil {
			return nil, fmt.Errorf("解析分类失败：%v", err)
		}

		// edit 修改 obj["items"]（没有这个字段按空列表处理）
		edit := func(obj *jsonObj) error {
			items, err := parseArr(obj.vals["items"])
			if err != nil {
				return fmt.Errorf("解析 items 失败：%v", err)
			}
			if items, err = fn(items); err != nil {
				return err
			}
			obj.set("items", joinArr(items))
			return nil
		}

		if menu < 0 {
			if err := edit(catObj); err != nil {
				return nil, err
			}
		} else {
			items, err := parseArr(catObj.vals["items"])
			if err != nil {
				return nil, fmt.Errorf("解析 items 失败：%v", err)
			}
			mi := nthNonNull(items, menu)
			if mi < 0 {
				return nil, errConfigChanged
			}
			menuObj, err := parseObj(items[mi])
			if err != nil {
				return nil, fmt.Errorf("解析子菜单失败：%v", err)
			}
			if err := edit(menuObj); err != nil {
				return nil, err
			}
			items[mi] = menuObj.marshal()
			catObj.set("items", joinArr(items))
		}
		cats[ci] = catObj.marshal()
		return cats, nil
	})
}

// saveMove 把一次交换写回 config.json。
func saveMove(path string, r moveRec) error {
	return editItems(path, r.Cat, r.Menu, func(items []json.RawMessage) ([]json.RawMessage, error) {
		fi, ti := nthNonNull(items, r.From), nthNonNull(items, r.To)
		if fi < 0 || ti < 0 || rawName(items[fi]) != r.FromName || rawName(items[ti]) != r.ToName {
			return nil, errConfigChanged
		}
		items[fi], items[ti] = items[ti], items[fi]
		return items, nil
	})
}

// deleteRec 记录一次删除条目。
type deleteRec struct {
	Cat, Menu int    // 同 moveRec
	Index     int    // 被删条目的序号
	Name      string // 被删条目的名称，用来核对配置没被改动
}

// saveDelete 把删除写回 config.json。
func saveDelete(path string, r deleteRec) error {
	return editItems(path, r.Cat, r.Menu, func(items []json.RawMessage) ([]json.RawMessage, error) {
		i := nthNonNull(items, r.Index)
		if i < 0 || rawName(items[i]) != r.Name {
			return nil, errConfigChanged
		}
		return append(items[:i], items[i+1:]...), nil
	})
}

// insertRec 记录一次“在某个条目右侧新建条目”。
type insertRec struct {
	Cat, Menu int             // 同 moveRec
	After     int             // 新条目插在第 After 个条目之后；-1 表示放在最前面（空列表）
	AfterName string          // 该条目的名称，用来核对配置没被改动
	Raw       json.RawMessage // 新条目的 JSON（见 newItemJSON / newMenuJSON）
}

// saveInsert 把新建的条目写回 config.json。
func saveInsert(path string, r insertRec) error {
	return editItems(path, r.Cat, r.Menu, func(items []json.RawMessage) ([]json.RawMessage, error) {
		return insertAfter(items, r.After, r.AfterName, r.Raw)
	})
}

// catInsertRec 记录一次“在某个分类右侧新建分类”。
type catInsertRec struct {
	After     int
	AfterName string
	Raw       json.RawMessage // 见 newCategoryJSON
}

// saveInsertCategory 把新建的分类写回 config.json。
func saveInsertCategory(path string, r catInsertRec) error {
	return editCategories(path, func(cats []json.RawMessage) ([]json.RawMessage, error) {
		return insertAfter(cats, r.After, r.AfterName, r.Raw)
	})
}

// insertAfter 把 raw 插到第 after 个（不含 null）元素之后；after < 0 插在最前面。
func insertAfter(items []json.RawMessage, after int, afterName string, raw json.RawMessage) ([]json.RawMessage, error) {
	at := -1
	if after >= 0 {
		ai := nthNonNull(items, after)
		if ai < 0 || rawName(items[ai]) != afterName {
			return nil, errConfigChanged
		}
		at = ai
	}
	items = append(items, nil)
	copy(items[at+2:], items[at+1:])
	items[at+1] = raw
	return items, nil
}

// fieldSet 是对条目的一个字段的修改：设置为字符串 Val，或（Del 为 true 时）删掉这个字段。
type fieldSet struct {
	Key   string
	Val   string
	Del   bool
	After string // 字段原本不存在时，插在这个字段后面（如 icon 放在 name 下一行）；空表示追加在最后
}

// apply 把字段修改应用到对象上。
func (o *jsonObj) apply(fields []fieldSet) {
	for _, f := range fields {
		if f.Del {
			o.del(f.Key)
		} else {
			o.setAfter(f.Key, jsonString(f.Val), f.After)
		}
	}
}

// setRec 记录一次修改条目的字段（重命名、改图标、设参数、快捷键）。
type setRec struct {
	Cat, Menu int    // 同 moveRec
	Index     int    // 条目序号
	Name      string // 修改前的名称，用来核对配置没被改动
	Fields    []fieldSet
}

// saveSet 把字段修改写回 config.json；条目里其余字段原样保留。
func saveSet(path string, r setRec) error {
	return editItems(path, r.Cat, r.Menu, func(items []json.RawMessage) ([]json.RawMessage, error) {
		i := nthNonNull(items, r.Index)
		if i < 0 || rawName(items[i]) != r.Name {
			return nil, errConfigChanged
		}
		obj, err := parseObj(items[i])
		if err != nil {
			return nil, fmt.Errorf("解析条目失败：%v", err)
		}
		obj.apply(r.Fields)
		items[i] = obj.marshal()
		return items, nil
	})
}

// catSetRec 记录一次修改分类的字段（重命名、改图标）。
type catSetRec struct {
	Index  int
	Name   string // 修改前的名称，用来核对配置没被改动
	Fields []fieldSet
}

// saveSetCategory 把分类的字段修改写回 config.json。
func saveSetCategory(path string, r catSetRec) error {
	return editCategories(path, func(cats []json.RawMessage) ([]json.RawMessage, error) {
		i := nthNonNull(cats, r.Index)
		if i < 0 || rawName(cats[i]) != r.Name {
			return nil, errConfigChanged
		}
		obj, err := parseObj(cats[i])
		if err != nil {
			return nil, fmt.Errorf("解析分类失败：%v", err)
		}
		obj.apply(r.Fields)
		cats[i] = obj.marshal()
		return cats, nil
	})
}

// catMoveRec 记录一次交换两个相邻分类。
type catMoveRec struct {
	From, To         int
	FromName, ToName string
}

// saveMoveCategory 把分类的交换写回 config.json。
func saveMoveCategory(path string, r catMoveRec) error {
	return editCategories(path, func(cats []json.RawMessage) ([]json.RawMessage, error) {
		fi, ti := nthNonNull(cats, r.From), nthNonNull(cats, r.To)
		if fi < 0 || ti < 0 || rawName(cats[fi]) != r.FromName || rawName(cats[ti]) != r.ToName {
			return nil, errConfigChanged
		}
		cats[fi], cats[ti] = cats[ti], cats[fi]
		return cats, nil
	})
}

// saveDeleteCategory 把分类的删除写回 config.json。
func saveDeleteCategory(path string, index int, name string) error {
	return editCategories(path, func(cats []json.RawMessage) ([]json.RawMessage, error) {
		i := nthNonNull(cats, index)
		if i < 0 || rawName(cats[i]) != name {
			return nil, errConfigChanged
		}
		return append(cats[:i], cats[i+1:]...), nil
	})
}

// winField 是对 window 对象的一个字段的修改：设置为 Raw（已编码的 JSON 值），或（Del 为 true 时）删掉。
type winField struct {
	Key string
	Raw json.RawMessage
	Del bool
}

// saveWindow 把窗口设置写回 config.json 的 window 对象；其余字段原样保留。
func saveWindow(path string, fields []winField) error {
	return editRoot(path, func(root *jsonObj) error {
		win := &jsonObj{vals: map[string]json.RawMessage{}}
		if raw := root.vals["window"]; len(bytes.TrimSpace(raw)) > 0 && strings.TrimSpace(string(raw)) != "null" {
			var err error
			if win, err = parseObj(raw); err != nil {
				return fmt.Errorf("解析 window 失败：%v", err)
			}
		}
		for _, f := range fields {
			if f.Del {
				win.del(f.Key)
			} else {
				win.set(f.Key, f.Raw)
			}
		}
		root.set("window", win.marshal())
		return nil
	})
}

// encodeJSON 编码成紧凑 JSON，不转义 < > &。
func encodeJSON(v any) json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimSpace(b.Bytes())
}

func jsonString(s string) json.RawMessage { return encodeJSON(s) }

// newItemJSON 生成程序 / 目录条目的 JSON（字段顺序固定）。
func newItemJSON(name, path, typ string) json.RawMessage {
	return encodeJSON(struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
	}{name, path, typ})
}

// newMenuJSON 生成（空的）子菜单条目的 JSON。
func newMenuJSON(name string) json.RawMessage {
	return encodeJSON(struct {
		Name  string   `json:"name"`
		Type  string   `json:"type"`
		Items []string `json:"items"`
	}{name, "menu", []string{}})
}

// newCategoryJSON 生成（空的）分类的 JSON。
func newCategoryJSON(name string) json.RawMessage {
	return encodeJSON(struct {
		Name  string   `json:"name"`
		Items []string `json:"items"`
	}{name, []string{}})
}

// ---------------------------------------------------------------
// 保持字段顺序、其余内容原样的 JSON 小工具
// ---------------------------------------------------------------

// jsonObj 是保持键顺序的 JSON 对象：值以原始文本保存，没改动的部分不会被重新编码。
type jsonObj struct {
	keys []string
	vals map[string]json.RawMessage
}

func parseObj(b []byte) (*jsonObj, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("不是 JSON 对象")
	}
	o := &jsonObj{vals: map[string]json.RawMessage{}}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, ok := t.(string)
		if !ok {
			return nil, errors.New("对象的键不是字符串")
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		if _, dup := o.vals[k]; !dup {
			o.keys = append(o.keys, k)
		}
		o.vals[k] = raw
	}
	return o, nil
}

// marshal 按原来的键顺序拼回对象。
func (o *jsonObj) marshal() []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		b.Write(o.vals[k])
	}
	b.WriteByte('}')
	return b.Bytes()
}

// set 设置字段的值；字段不存在时追加在最后。
func (o *jsonObj) set(key string, raw json.RawMessage) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = raw
}

// setAfter 设置字段的值：字段已存在就原位替换；不存在就插在 after 字段的后面
// （after 也不存在时追加在最后）。
func (o *jsonObj) setAfter(key string, raw json.RawMessage, after string) {
	if _, ok := o.vals[key]; !ok {
		pos := len(o.keys)
		for i, k := range o.keys {
			if k == after {
				pos = i + 1
				break
			}
		}
		o.keys = append(o.keys, "")
		copy(o.keys[pos+1:], o.keys[pos:])
		o.keys[pos] = key
	}
	o.vals[key] = raw
}

// del 删掉字段（不存在就什么也不做）。
func (o *jsonObj) del(key string) {
	if _, ok := o.vals[key]; !ok {
		return
	}
	delete(o.vals, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

func parseArr(raw json.RawMessage) ([]json.RawMessage, error) {
	var arr []json.RawMessage
	if len(bytes.TrimSpace(raw)) == 0 { // 没有这个字段：按空数组
		return arr, nil
	}
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil, err
	}
	return arr, nil
}

// joinArr 把原始元素拼回数组（不经过 json.Marshal，避免它把 < > & 转义掉）。
func joinArr(items []json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('[')
	for i, it := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(it)
	}
	b.WriteByte(']')
	return b.Bytes()
}

// nthNonNull 返回数组里第 n 个非 null 元素的下标（读取配置时 null 项会被丢掉，序号按去掉后的算）；没有返回 -1。
func nthNonNull(items []json.RawMessage, n int) int {
	if n < 0 {
		return -1
	}
	for i, it := range items {
		if strings.TrimSpace(string(it)) == "null" {
			continue
		}
		if n == 0 {
			return i
		}
		n--
	}
	return -1
}

func rawName(raw json.RawMessage) string {
	var v struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.Name
}

// writeFileAtomic 先写临时文件再改名，写到一半断电 / 出错也不会损坏原来的配置。
func writeFileAtomic(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ---------------------------------------------------------------
// 后台保存队列：按操作的先后顺序逐个写回（修改之间有先后依赖，不能并发乱序写）
// ---------------------------------------------------------------

type saveJob struct {
	run   func() error // 实际的写回动作（saveMove / saveInsert）
	onErr func(error)
}

var (
	saveMu      sync.Mutex
	saveJobs    []saveJob
	saveRunning bool
)

// enqueueSave 把一次修改放进队列，由后台 goroutine 依次写回文件（不阻塞界面线程）。
func enqueueSave(j saveJob) {
	saveMu.Lock()
	saveJobs = append(saveJobs, j)
	start := !saveRunning
	saveRunning = true
	saveMu.Unlock()
	if start {
		go drainSaves()
	}
}

func drainSaves() {
	for {
		saveMu.Lock()
		if len(saveJobs) == 0 {
			saveRunning = false
			saveMu.Unlock()
			return
		}
		j := saveJobs[0]
		saveJobs = saveJobs[1:]
		saveMu.Unlock()

		if err := j.run(); err != nil {
			saveMu.Lock()
			saveJobs = nil // 出错后面的交换也不再写（顺序已经对不上了），只提示一次
			saveMu.Unlock()
			if j.onErr != nil {
				j.onErr(err)
			}
		}
	}
}
