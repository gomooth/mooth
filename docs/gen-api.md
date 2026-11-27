# gen-api - 生成 API 代码

在既有领域模块的面内生成业务域代码（动宾命名：`gen` + `api`）。产物落
quick-server-template 的新模块结构（`TEMPLATE_LAYOUT_V2`，spec §8）：

- controller 落 `modules/<m>/<face>/<domain>/`（面包域子目录）
- service/request/response 落 `modules/<m>/internal/service/<face>/<domain>/`（能力包）
- 路由分组文件落 `modules/<m>/<face>/<domain>.go`（`register<Domain>` 面内私有函数）

## 使用

```bash
# 模块 order 的用户面生成 product 业务域（全端点）
mooth gen-api -c user -m order -d product -e all

# 业务域缺省与模块同名（单模块单域起步）
mooth gen-api -c admin -m order -e write

# 只读端点
mooth gen-api -c user -m order -d product -e read
```

缺参数时进入交互式模式（面端口 / 模块树 / 端点逐项询问）。

## 参数

| 参数 | 缩写 | 必填 | 说明 |
|------|------|------|------|
| `--client` | `-c` | 是 | 面端口：`user` / `admin` / `openapi` |
| `--module` | `-m` | 是 | 目标模块树名（`modules/<m>`，须已由 `mooth new-module` 创建） |
| `--domain` | `-d` | 否 | 业务域（`modules/<m>/<face>/<domain>/`；缺省与模块同名） |
| `--endpoint` | `-e` | 否 | 端点类型（默认 `all`）：`all` / `read` / `write` |

### 面端口选择

| 端口 | 面包 | 服务对象 |
|------|------|---------|
| `user` | `userapi`（:8000） | 登录用户（JWT + 角色） |
| `admin` | `adminapi`（:8001） | 管理后台（ToB 运营） |
| `openapi` | `openapi`（:8002） | 第三方应用（AppID + 签名） |

### 端点类型

- `all`：分页、创建、详情、修改、删除
- `read`：分页、详情
- `write`：创建、修改、删除

## 生成的文件结构

`mooth gen-api -c user -m order -d product -e all` 生成：

```
modules/order/
├── userapi/
│   ├── product/
│   │   └── controller.go        # Controller（薄：参数解析与响应封装）
│   └── product.go               # registerProduct 路由分组（package userapi）
└── internal/service/user/product/
    ├── service.go               # Service（能力包，导出）
    ├── request.go               # PaginateRequest / CreateRequest / ModifyRequest
    └── response.go              # entity（能力包私有）
```

## 路由挂载（手工一步）

路由分组函数不会自动注入——在面包 `main.go` 的 `NOTE` 锚处手工调用：

```go
// modules/order/userapi/main.go
func Register(router *gin.Engine) {
	// NOTE: 受保护路由分组在此注册
	registerProduct(router)
}
```

## 校验行为

- 面端口不在白名单 → 报错并列出合法值
- `--module` / `--domain` 为非法标识符（大写、连字符、数字开头等）→ 拒绝（与小写字母数字规则一致）
- `modules/<m>` 不存在 → 拒绝并提示先 `mooth new-module`
