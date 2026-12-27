package termsim

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// omap — карта, которая помнит порядок ключей и сохраняет его в JSON.
type omap[V any] struct {
	keys []string
	m    map[string]V
}

func newMap[V any]() *omap[V] { return &omap[V]{m: map[string]V{}} }

func (o *omap[V]) set(k string, v V) {
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.m[k] = v
}

func (o *omap[V]) has(k string) bool { _, ok := o.m[k]; return ok }

func (o *omap[V]) del(k string) {
	if !o.has(k) {
		return
	}
	delete(o.m, k)
	for i, x := range o.keys {
		if x == k {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			return
		}
	}
}

func (o *omap[V]) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		vj, err := json.Marshal(o.m[k])
		if err != nil {
			return nil, err
		}
		b.Write(kj)
		b.WriteByte(':')
		b.Write(vj)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (o *omap[V]) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	t, err := d.Token()
	if err != nil {
		return err
	}
	if t != json.Delim('{') {
		return fmt.Errorf("ожидался объект")
	}
	*o = *newMap[V]()
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return err
		}
		var v V
		if err := d.Decode(&v); err != nil {
			return err
		}
		o.set(k.(string), v)
	}
	_, err = d.Token()
	return err
}
