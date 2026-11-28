package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrevalidateAdd 拒绝矩阵（终审 I-1 校验前移）：prevalidateAdd 是
// add-consumer/add-producer 在引擎连带启用（ensureEngineEnabled——会改写模板仓
// 四处：go get + engines.go 插块 + tidy + config 追加）之前的全参数校验。本函数
// 零写入、不触 engineenable——下列任一非法参数被拒时，Run 中先 os.Exit、
// ensureEngineEnabled 不执行，引擎接线不可能被触发（含「非 qst 根 + 非法引擎名」
// 场景：碰 engines.go 之前就被拒，不再误导报「非模板仓根」）。错误口径与
// newmod.AddConsumer/AddProducer 同源（ResolveEngine/ValidateTopic 导出复用，
// --kafka-group 与模块存在性 cmd 层薄实现、措辞对齐）。
func TestPrevalidateAdd(t *testing.T) {
	cases := []struct {
		name       string
		module     string
		topic      string
		engine     string
		kafkaGroup string
		want       string
	}{
		// 终审 I-1 原案：非法 topic + 非默认引擎组合——接线前被拒
		{"非法topic加kafka", "order", "Order.Created", "kafka", "", "topic"},
		{"空topic加rabbitmq", "order", "", "rabbitmq", "", "topic"},
		// 非法引擎名在任何接线（含 engines.go 读取）之前被拒
		{"非法引擎名", "order", "order.created", "kafkka", "", "非法引擎"},
		{"大写引擎名", "order", "order.created", "Kafka", "", "非法引擎"},
		// --kafka-group 需 --engine kafka（防静默生成被挂载期忽略的 Group 登记）
		{"kafkaGroup配redis", "order", "order.created", "redis", "g1", "--kafka-group 需 --engine kafka"},
		{"kafkaGroup配缺省引擎", "order", "order.created", "", "g1", "--kafka-group 需 --engine kafka"},
		{"kafkaGroup配httpsqs", "order", "order.created", "httpsqs", "g1", "--kafka-group 需 --engine kafka"},
		// 模块存在性（接线前被拒）
		{"模块不存在", "ghost", "order.created", "kafka", "", "ghost"},
	}
	for _, tc := range cases {
		err := prevalidateAdd(tc.module, tc.topic, tc.engine, tc.kafkaGroup)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: 应报含 %q 的错误，实际: %v", tc.name, tc.want, err)
		}
	}
}

// TestPrevalidateAddPass 放行路径：合法引擎（空串归 redis 缺省）+ 合法 topic +
// 模块存在时校验通过——引擎接线只对合法参数放行（随后才由 ensureEngineEnabled
// 执行）。kafka group 仅在 kafka 引擎下放行。
func TestPrevalidateAddPass(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join("modules", "order"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, engine := range []string{"", "redis", "kafka", "httpsqs", "rabbitmq"} {
		if err := prevalidateAdd("order", "order.created", engine, ""); err != nil {
			t.Errorf("引擎 %q 合法参数应放行，实际: %v", engine, err)
		}
	}
	if err := prevalidateAdd("order", "order.created", "kafka", "order-recorder"); err != nil {
		t.Errorf("kafka 引擎带 kafka group 应放行，实际: %v", err)
	}
}
