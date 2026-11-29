package queuer

// fixture 假注册形态：自定义 mqReg 使行级子串（mqhelper.RegisterEngine("redis"
// 等）可命中 engineenable/doctor 的行级判断，同时不引真实依赖、go build 可过。
type mqReg struct{}

func (mqReg) RegisterEngine(name string, v any)   {}
func (mqReg) RegisterProducer(name string, v any) {}

var mqhelper mqReg

func init() {
	mqhelper.RegisterEngine("redis", nil)
	mqhelper.RegisterProducer("redis", nil)
}
