package jobs

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/umodel/umodeltest"
)

// umodelReq 是模拟 uModel 请求记录的别名。
type umodelReq = umodeltest.Req

// decodeGzip 解压 gzip JSON 到 v。
func decodeGzip(payload []byte, v any) error {
	r, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }
