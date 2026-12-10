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

// editItems 读取配置文件，找到“分类 cat 里的条目列表”（menu >= 0 时是其中第 menu 个子菜单的子项列表），
// 交给 fn 修改，再写回。cat、menu 都是读取配置后（去掉 null 项之后）的序号。
//
// 只改动目标列表：其余内容原样保留（字段顺序、路径写法、%环境变量% 都不动），
// 不会把读取时展开过的路径写回去。文件会按 2 空格重新缩进；
// 路径里单个的 \ 会按标准 JSON 写成 \\（读取时两种写法等价）。
func editItems(path string, cat, menu int, fn func(items []json.RawMessage) ([]json.RawMessage, error)) error {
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
	cats, err := parseArr(root.vals["categories"])
	if err != nil {
		return fmt.Errorf("解析 categories 失败：%v", err)
	}
	ci := nthNonNull(cats, cat)
	if ci < 0 {
		return errConfigChanged
	}
	catObj, err := parseObj(cats[ci])
	if err != nil {
		return fmt.Errorf("解析分类失败：%v", err)
	}

	// edit 修改 obj["items"]
	edit := func(obj *jsonObj) error {
		items, err := parseArr(obj.vals["items"])
		if err != nil {
			return fmt.Errorf("解析 items 失败：%v", err)
		}
		items, err = fn(items)
		if err != nil {
			return err
		}
		obj.vals["items"] = joinArr(items)
		return nil
	}

	if menu < 0 {
		if err := edit(catObj); err != nil {
			return err
		}
	} else {
		items, err := parseArr(catObj.vals["items"])
		if err != nil {
			return fmt.Errorf("解析 items 失败：%v", err)
		}
		mi := nthNonNull(items, menu)
		if mi < 0 {
			return errConfigChanged
		}
		menuObj, err := parseObj(items[mi])
		if err != nil {
			return fmt.Errorf("解析子菜单失败：%v", err)
		}
		if err := edit(menuObj); err != nil {
			return err
		}
		items[mi] = menuObj.marshal()
		catObj.vals["items"] = joinArr(items)
	}
	cats[ci] = catObj.marshal()
	root.vals["categories"] = joinArr(cats)

	var out bytes.Buffer
	if err := json.Indent(&out, root.marshal(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return writeFileAtomic(path, out.Bytes())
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

// insertRec 记录一次“在某个条目右侧新建条目”。
type insertRec struct {
	Cat, Menu  int    // 同 moveRec
	After      int    // 新条目插在第 After 个条目之后
	AfterName  string // 该条目的名称，用来核对配置没被改动
	Name, Path string // 新条目
	Type       string // 新条目的类型：app / folder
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

// newItemJSON 生成新条目的 JSON（不转义 < > &，字段顺序固定）。
func newItemJSON(name, path, typ string) (json.RawMessage, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
	}{name, path, typ})
	return bytes.TrimSpace(b.Bytes()), err
}

// saveInsert 把新建的条目写回 config.json。
func saveInsert(path string, r insertRec) error {
	raw, err := newItemJSON(r.Name, r.Path, r.Type)
	if err != nil {
		return err
	}
	return editItems(path, r.Cat, r.Menu, func(items []json.RawMessage) ([]json.RawMessage, error) {
		ai := nthNonNull(items, r.After)
		if ai < 0 || rawName(items[ai]) != r.AfterName {
			return nil, errConfigChanged
		}
		items = append(items, nil)
		copy(items[ai+2:], items[ai+1:])
		items[ai+1] = raw
		return items, nil
	})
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

func parseArr(raw json.RawMessage) ([]json.RawMessage, error) {
	var arr []json.RawMessage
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
