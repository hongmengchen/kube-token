package main

import (
	"encoding/json"
	"io"
)

// Only fixed text may cross the desktop boundary, even on transport errors.
type hdStatus string

const (
	hdOK       hdStatus = "ok"
	hdExpiring hdStatus = "expiring"
	hdInvalid  hdStatus = "invalid"
	hdUnknown  hdStatus = "unknown"
)

func writeHDCheck(out io.Writer, status hdStatus) error {
	message := "暂时无法确认凭据状态"
	switch status {
	case hdOK:
		message = "凭据检查通过"
	case hdExpiring:
		message = "凭据即将到期"
	case hdInvalid:
		message = "凭据已过期或被拒绝"
	default:
		status = hdUnknown
	}
	return json.NewEncoder(out).Encode(struct {
		Protocol int      `json:"protocol"`
		Status   hdStatus `json:"status"`
		Message  string   `json:"message"`
	}{2, status, message})
}
