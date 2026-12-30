package tray

import "testing"

func TestFormatTooltip(t *testing.T) {
	cases := []struct {
		name   string
		status Status
		node   string
		reason string
		want   string
	}{
		{
			name:   "on_with_node",
			status: StatusOn,
			node:   "新加坡 01 | 三网推荐",
			want:   "FlowGate · 分流开启 · 新加坡 01 | 三网推荐",
		},
		{
			name:   "on_without_node",
			status: StatusOn,
			node:   "",
			want:   "FlowGate · 分流开启",
		},
		{
			name:   "off",
			status: StatusOff,
			node:   "新加坡 01",
			want:   "FlowGate · 分流关闭",
		},
		{
			name:   "error_with_reason",
			status: StatusError,
			reason: "端口 17897 冲突",
			want:   "FlowGate · 异常：端口 17897 冲突",
		},
		{
			name:   "error_without_reason",
			status: StatusError,
			reason: "",
			want:   "FlowGate · 异常：请检查运行状态",
		},
		{
			name:   "error_sanitizes_newlines",
			status: StatusError,
			reason: "端口冲突\n请更换端口",
			want:   "FlowGate · 异常：端口冲突 请更换端口",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatTooltip(tc.status, tc.node, tc.reason)
			if got != tc.want {
				t.Fatalf("FormatTooltip(%v, %q, %q) = %q, want %q", tc.status, tc.node, tc.reason, got, tc.want)
			}
		})
	}
}
