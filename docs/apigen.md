
# apigen - 生成API代码

```bash
# 生成完整的API代码（所有端点）
mooth apigen --client=admin --module=product --endpoint=all

# 生成只读API代码（分页和详情）
mooth apigen --client=user --module=order --endpoint=read

# 生成只写API代码（创建、修改、删除）
mooth apigen --client=admin --module=category --endpoint=write

# 使用短参数
mooth apigen -c admin -m product -e all
```

## 参数说明

| 参数 | 缩写 | 必填 | 说明 | 有效值 |
|------|------|------|------|--------|
| `--client` | `-c` | 是 | 客户端类型 | `admin`, `user` |
| `--module` | `-m` | 是 | 模块名称（小写，单数形式） | 小写字母，如 `product`, `order`, `category` |
| `--endpoint` | `-e` | 否 | 端点类型（默认: `all`） | `all`, `read`, `write` |

### 客户端类型说明

- **`admin`**: 管理后台（toB）
- **`user`**: 用户端（toC）

### 端点类型说明

- **`all`**: 生成所有端点（分页、创建、详情、修改、删除）
- **`read`**: 生成只读端点（分页、详情）
- **`write`**: 生成只写端点（创建、修改、删除）

## 生成的文件结构

运行 `mooth apigen --client=admin --module=product --endpoint=all` 会生成以下文件：

```
internal/app/http/internal/
├── api/
│   └── admin/
│       └── product/
│           ├── controller.go    # 控制器
│           ├── service.go       # 服务层接口和实现
│           ├── request.go       # 请求结构体
│           └── response.go      # 响应结构体
└── route/
    └── admin/
        └── product.go           # 路由注册
```
