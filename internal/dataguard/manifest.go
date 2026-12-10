package dataguard

import "encoding/json"

// marshalManifest 用缩进 JSON 输出，方便用户直接阅读快照内容。
func marshalManifest(manifest Manifest) ([]byte, error) {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
