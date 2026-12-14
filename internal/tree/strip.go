package tree

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
)

// Strip reduces poe2db's tree JSON to the fields Parse reads (sprites,
// assets, icons, positions of groups and full gem cards are dropped), one
// node per line so fixture diffs stay readable.
func Strip(data []byte) ([]byte, error) {
	var raw rawTree
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("{\n")
	write := func(key string, v any, comma bool) error {
		j, err := json.Marshal(v)
		if err != nil {
			return err
		}
		b.WriteString(strconv.Quote(key) + ":")
		b.Write(j)
		if comma {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
		return nil
	}
	if err := write("tree", raw.Tree, true); err != nil {
		return nil, err
	}
	if raw.Points != nil {
		if err := write("points", raw.Points, true); err != nil {
			return nil, err
		}
	}
	if err := write("classes", raw.Classes, true); err != nil {
		return nil, err
	}
	if err := write("skillOverrides", raw.SkillOverrides, true); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(raw.Nodes))
	for k := range raw.Nodes {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		x, errA := strconv.Atoi(a)
		y, errB := strconv.Atoi(b)
		switch {
		case errA != nil && errB != nil:
			return 0
		case errA != nil:
			return -1 // "root" first
		case errB != nil:
			return 1
		}
		return x - y
	})
	b.WriteString(`"nodes":{` + "\n")
	for i, k := range keys {
		if err := write(k, raw.Nodes[k], i < len(keys)-1); err != nil {
			return nil, err
		}
	}
	b.WriteString("}}\n")
	return b.Bytes(), nil
}
