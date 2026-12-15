---
title: 数据库
weight: 80
---

`internal/framework/database` 提供 GoFrame gdb 风格的数据库访问层：多分组配置、一行式 `link` 连接串、连接池、`debug` SQL 日志、`dryRun`、链式 `Model`、事务与关联预加载，底层由 GORM 执行。通过 `db.Gorm()` 还可以直接使用 GORM 的全部能力。

## 快速启用（3 步）

> [!NOTE]
> 默认配置下 `database` 段是注释状态，服务使用内存仓储，无需数据库即可运行（重启后数据清空）。下面的步骤把它切换到数据库仓储。

### 1. 启动数据库并建表

用 Docker 启动一个 MySQL（`MYSQL_DATABASE` 会自动创建 `demo` 库）：

```bash
docker run -d --name gt-mysql \
  -p 3306:3306 \
  -e MYSQL_ROOT_PASSWORD=123456 \
  -e MYSQL_DATABASE=demo \
  mysql:8.4
```

等容器就绪（日志出现 `ready for connections`）后导入项目自带的建表脚本：

```bash
docker exec -i gt-mysql mysql -uroot -p123456 demo < sql/init.sql
```

已有 MySQL 时直接执行：

```bash
mysql -h 127.0.0.1 -P 3306 -u root -p -e "CREATE DATABASE IF NOT EXISTS demo DEFAULT CHARSET utf8mb4;"
mysql -h 127.0.0.1 -P 3306 -u root -p demo < sql/init.sql
```

> [!TIP]
> `sql/init.sql` 只创建示例表 `hello_greeting`；若配置了 `database.default.prefix`，需要同步给表名加前缀。不想装 MySQL 时可用内置的纯 Go SQLite（`type: sqlite`、`name: demo.db`，无需 CGO），自行建同结构表即可。

### 2. 配置连接

两种方式任选其一；`.env` 优先级最高，且不需要修改 YAML。

**方式 A：`.env`（推荐本地开发，文件已在 `.gitignore` 中）**

```dotenv
DATABASE_DEFAULT_TYPE=mysql
DATABASE_DEFAULT_HOST=127.0.0.1
DATABASE_DEFAULT_PORT=3306
DATABASE_DEFAULT_USER=root
DATABASE_DEFAULT_PASS=123456
DATABASE_DEFAULT_NAME=demo
DATABASE_DEFAULT_DEBUG=true
```

**方式 B：YAML** —— 取消 `config/app.base.yaml` 中 `database` 段的注释，或新建 `config/app.local.yaml` 只写这一段：

```yaml
database:
  default:
    type: mysql
    host: 127.0.0.1
    port: 3306
    user: root
    pass: ${DB_PASS:123456}
    name: demo
    charset: utf8mb4
    debug: true
```

### 3. 启动并确认生效

```bash
make run
```

启动日志依次出现下面两行，说明已经连上数据库并切换到数据库仓储：

```text
INFO  数据库连接成功  module=database event=database.connect group=default driver=mysql target=127.0.0.1:3306/demo
INFO  使用数据库仓储  module=app event=init group=default driver=mysql
```

随后验证接口：

```bash
curl "http://localhost:8080/api/v1/hello?name=alice"
curl "http://localhost:8080/api/v1/hello/history?limit=5"
# {"code":200,"data":[{"message":"hello, alice"}]}
```

`debug: true` 时日志会输出 `event=database.sql` 的 SQL 记录（自动带当前请求的 `request_id` / `trace_id`）。重启服务后再次查询 `history`，数据仍在，说明确实落到了数据库。

> [!WARNING]
> 启动日志若出现 `数据库初始化失败 ... 连接失败`，服务会直接退出：请检查 MySQL 是否已启动、host/port/user/pass/name 是否正确。日志显示 `未配置数据库，使用内存仓储` 则说明没有读到任何 `database` 配置（检查 `.env` 位置与变量名，或 YAML 段是否已取消注释）。

完整的多组件联动（MySQL + 数据库仓储 + local / Jaeger 链路追踪）见 [完整示例：数据库 + 链路追踪]({{< relref "/docs/full-example" >}})。

## 驱动支持

| type | 说明 | 需要导入 |
| --- | --- | --- |
| `mysql` / `mariadb` | GORM MySQL 方言 | `_ "github.com/go-sql-driver/mysql"`（模板入口已内置） |
| `pgsql` / `postgres` / `postgresql` | GORM PostgreSQL 方言 | 无需额外导入 |
| `sqlite` / `sqlite3` | 纯 Go SQLite 驱动（`github.com/glebarez/sqlite`，无需 CGO） | 无需额外导入 |

其他数据库可同时提供 `driver` 与 `dsn`（原生 DSN 逃生舱）。

## 配置

### link 一行写法

格式：`type:user:pass@protocol(address)/dbname?params`，也接受不带密码的简写 `mysql:root@tcp(127.0.0.1:3306)/app`。

```yaml
database:
  default:
    link: "mysql:root:123456@tcp(127.0.0.1:3306)/demo?charset=utf8mb4&loc=Local&parseTime=true"
```

### 拆开字段

```yaml
database:
  default:
    type: mysql        # 默认 mysql
    host: 127.0.0.1    # 默认 127.0.0.1
    port: 3306         # mysql 默认 3306，pgsql 默认 5432
    user: root
    pass: ${DB_PASS:123456}
    name: demo
    charset: utf8mb4   # mysql 默认 utf8mb4
    debug: true        # 输出 SQL 日志（Info 级别，走 logx）
    dryRun: false      # 只打印 SQL 不执行
    prefix: ""         # 表名前缀
    maxIdleConnCount: 10
    maxOpenConnCount: 100
    maxConnLifeTime: 30m
```

其他字段：`driver`（覆盖默认 database/sql 驱动名）、`dsn`（原生 DSN，填写后忽略拼装字段）、`protocol`（`tcp` / `unix`）、`params`（追加连接参数，如 `loc=Local&parseTime=true`）。sqlite 的 `name` 为文件路径或 `:memory:`。

- 两者同时配置时，非空字段覆盖 `link` 中解析出的值；`params` 里显式指定的参数优先于默认值。
- 多分组：再写一套 `database.user`，代码里用 `manager.DB("user")` 获取。
- 环境变量覆盖：`DATABASE_DEFAULT_HOST`、`DATABASE_DEFAULT_PORT`、`DATABASE_DEFAULT_PASS`、`DATABASE_DEFAULT_DEBUG=true` 等。
- 连接池默认值：`maxIdleConnCount=10`、`maxOpenConnCount=100`、`maxConnLifeTime=30m`；sqlite 默认均为 1。

## 管理器与连接

```go
manager, err := database.New(cfg.Database)       // 只创建管理器，首次 DB() 时才真正建连并 Ping
if err != nil {
    return err
}
defer manager.Close()

db, err := manager.DB()          // 默认分组 default
userDB, err := manager.DB("user") // 指定分组
```

| API | 说明 |
| --- | --- |
| `database.New(cfg, opts...)` | 创建管理器；`WithPingTimeout(d)` 调整建连超时 |
| `manager.DB(name...)` / `manager.Gorm(name...)` | 获取分组的 `*DB` / `*gorm.DB` |
| `manager.Groups()` / `Has(name)` / `Ping(ctx)` / `Close()` | 分组列表 / 是否存在 / 探活 / 关闭全部连接 |
| `database.Open(cfg, opts...)` | 创建并设为全局默认管理器，之后可用 `database.Get(name...)` / `database.Close()` |
| `db.Group()` / `Driver()` / `Prefix()` | 分组名 / 驱动名 / 表前缀 |
| `db.Std()` | 底层 `*sql.DB` |
| `db.Gorm()` | 底层 `*gorm.DB`（已应用表前缀与日志配置） |
| `db.Ping(ctx)` / `db.Close()` | 探活 / 关闭连接 |

## 原生 SQL

统一使用 `?` 占位符，PostgreSQL 会自动转换为 `$1`、`$2`：

```go
res, err := db.Exec(ctx, "UPDATE hello_greeting SET message = ? WHERE id = ?", "hi", 1)
rows, err := db.Query(ctx, "SELECT id, message FROM hello_greeting WHERE id = ?", 1) // 记得 rows.Close()

rec, err := db.GetOne(ctx, "SELECT id, message FROM hello_greeting WHERE id = ?", 1) // 无数据返回 nil, nil
recs, err := db.GetAll(ctx, "SELECT id, message FROM hello_greeting")
val, err := db.GetValue(ctx, "SELECT message FROM hello_greeting WHERE id = ?", 1)
count, err := db.GetCount(ctx, "SELECT COUNT(*) FROM hello_greeting")
```

## 链式 Model

```go
records, err := db.Model("hello_greeting").Ctx(ctx).
    Fields("id", "message").
    Where("id >", 0).
    OrderDesc("id").
    Limit(10).
    All()
msg := records[0].String("message")
```

### 链式方法

| 分类 | 方法 | 说明 |
| --- | --- | --- |
| 上下文 | `Ctx(ctx)` | 传入请求上下文，日志与追踪自动继承 `request_id` / `trace_id` |
| 表 | `db.Model(table)` | 表名自动拼接 `database.prefix` |
| | `db.Table(table)` | 使用原始表名，不拼前缀 |
| 字段 | `Fields(fields...)` | 指定查询列 |
| 条件 | `Where(column, value...)` | 等值 / IN / 运算符 / 原始条件，见下表 |
| | `WhereIn(column, values)` / `WhereNotIn(column, values)` | IN / NOT IN；空切片生成 `1 = 0`，不产生非法 SQL |
| | `WhereNull(column)` / `WhereNotNull(column)` | IS NULL / IS NOT NULL |
| 排序 | `Order(orders...)` | 原始 ORDER BY 片段，如 `Order("id DESC")` |
| | `OrderAsc(column)` / `OrderDesc(column)` | 单列升序 / 降序 |
| 分页 | `Limit(n)` / `Offset(n)` / `Page(page, size)` | 页码从 1 开始 |
| 数据 | `Data(data)` | 写入数据：`map[string]any` 或结构体 |
| 查询 | `One()` / `All()` | 返回 `Record` / `Records` |
| | `Value(column)` | 单行单列的值 |
| | `Count(column...)` | COUNT，可指定列（默认 `*`） |
| | `Scan(dest)` | 扫描到结构体或结构体切片 |
| 写入 | `Insert()` | 返回 `sql.Result` |
| | `InsertAndGetID()` | 插入并返回自增主键 `int64` |
| | `Update()` | 需要 `Data` 与 `Where` 条件 |
| | `Delete()` | 必须带 `Where` 条件 |
| 主键 | `PrimaryKey(column)` | 指定非 `id` 主键列，用于 PostgreSQL RETURNING |
| 关联 | `HasMany` / `HasOne` / `BelongsTo` / `BelongsToMany` | 关联预加载 |
| | `With(...)` / `WithAll()` / `Preload(...)` | 按结构体 `orm` 标签预加载 |

### Where 写法

```go
Where("id", 1)                      // id = ?
Where("id", []int{1, 2})            // id IN (?, ?)
Where("age >", 18)                  // age > ?
Where("name LIKE ?", "%gt%")        // 含 ? 时按原始条件处理
Where("deleted_at IS NULL")         // 不传值时按原始条件处理
```

列名会做标识符校验，非法列名直接返回错误而不是拼接 SQL。

### 写入

```go
// 插入
res, err := db.Model("hello_greeting").Ctx(ctx).
    Data(map[string]any{"message": "hello, gt"}).
    Insert()

// 插入并返回自增主键
// MySQL / SQLite 使用 LastInsertId；PostgreSQL 自动改用 RETURNING 取回主键
id, err := db.Model("hello_greeting").Ctx(ctx).
    Data(map[string]any{"message": "hello, gt"}).
    InsertAndGetID()

// 非 id 主键时指定主键列（PostgreSQL RETURNING 使用）
id, err = db.Model("users").Ctx(ctx).PrimaryKey("uid").
    Data(map[string]any{"name": "alice"}).
    InsertAndGetID()

// 更新：必须带 Data 与 Where
res, err = db.Model("hello_greeting").Ctx(ctx).
    Data(map[string]any{"message": "updated"}).
    Where("id", id).
    Update()

// 删除：必须带 Where
res, err = db.Model("hello_greeting").Ctx(ctx).Where("id", id).Delete()
```

> [!WARNING]
> `Update` 与 `Delete` 强制要求带 `Where` 条件，避免误操作整表；确实需要整表操作时请显式使用 `db.Exec(ctx, "UPDATE ...")`。`dryRun` 模式下返回的 `sql.Result` 的 `RowsAffected` 为 `-1`。

### 记录访问

`Record` 是 `map[string]any` 的增强类型，`Records` 是 `[]Record`：

```go
msg := rec.String("message")
id := rec.Int64("id")
n := rec.Int("count")
f := rec.Float64("score")
ok := rec.Bool("enabled")
t := rec.Time("created_at")
m := rec.Map()          // 转成普通 map[string]any
rec.Has("message")      // 是否存在该列
rec.IsEmpty()           // 是否为空记录
rec.Value("message")    // 原始 any 值
```

### 扫描到结构体

```go
type Greeting struct {
    ID        int64  `db:"id"`
    Message   string `db:"message"`
    CreatedAt string `db:"created_at"`
}

var items []Greeting
err := db.Model("hello_greeting").Ctx(ctx).OrderDesc("id").Limit(10).Scan(&items)

var one Greeting
err = db.Model("hello_greeting").Ctx(ctx).Where("id", 1).Scan(&one)
```

列名匹配规则：`db` 标签优先，否则字段名转 snake_case；大小写与下划线不敏感；NULL 扫描到非指针字段保留零值，扫描到指针字段为 `nil`。

## 关联预加载

### 显式关联方法

结果挂在每条记录的关联表名键下（类型 `Record` / `Records`），`Scan` 到结构体时自动填充嵌套字段：

```go
// 一对多：orders.user_id = users.id（localKey 默认 id）
records, err := db.Model("users").Ctx(ctx).HasMany("orders", "user_id").All()
orders := records[0]["orders"].(database.Records)

// 一对一：profiles.user_id = users.id
records, err = db.Model("users").Ctx(ctx).HasOne("profiles", "user_id").All()

// 从属：orders.user_id = users.id（第三个参数为关联表列，默认 id）
records, err = db.Model("orders").Ctx(ctx).BelongsTo("users", "user_id").All()

// 多对多：通过中间表 user_role 关联 roles
records, err = db.Model("users").Ctx(ctx).
    BelongsToMany("roles", "user_role", "user_id", "role_id", "id", "id").All()
```

### orm 标签 + With / WithAll

```go
type User struct {
    ID      int64    `db:"id"`
    Name    string   `db:"name"`
    Orders  []Order  `orm:"with:user_id"`                       // orders.user_id = users.id
    Profile *Profile `orm:"with:user_id,table:profiles"`        // 默认关联表名为字段名转 snake_case
    Company *Company `orm:"with:id=company_id,table:companies"` // companies.id = users.company_id
}

var users []User
err := db.Model("users").Ctx(ctx).WithAll().Scan(&users)       // 加载全部标签关联
err = db.Model("users").Ctx(ctx).With("Orders").Scan(&users)   // 只加载指定关联
err = db.Model("users").Ctx(ctx).Preload("Orders", "Profile").Scan(&users) // 同 With
```

`orm:"with:..."` 的写法：`with:user_id` 表示关联表 `user_id = 当前表 id`；`with:id=company_id` 表示关联表 `id = 当前表 company_id`；`table:xxx` 可显式指定关联表名。

## 事务

```go
err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
    _, err := tx.Model("hello_greeting").Ctx(ctx).
        Data(map[string]any{"message": "in tx"}).Insert()
    if err != nil {
        return err // 返回错误自动回滚
    }
    if _, err := tx.Exec(ctx, "UPDATE counters SET n = n + 1 WHERE id = ?", 1); err != nil {
        return err
    }
    return nil // 返回 nil 自动提交
})
```

- 回调返回 `nil` 提交，返回错误或 panic 回滚（panic 会继续向上抛出）；
- 回调内必须使用 `tx` 上的方法或 `tx.Model(...)`，不要使用外层 `db`，否则语句不在事务内；
- 不支持嵌套事务，回调内不要再调用 `DB.Transaction`；
- `Tx` 提供与 `DB` 相同的 `Model` / `Table` / `Exec` / `Query` / `GetOne` / `GetAll` / `GetValue` / `GetCount` / `Gorm()`；
- `dryRun` 模式下只打印 `BEGIN` / `COMMIT` / `ROLLBACK` 与 SQL 日志，不真正开启事务。

## 直接使用 GORM

`db.Gorm()` 返回底层 `*gorm.DB`（已应用 `database.prefix` 与日志配置），`tx.Gorm()` 返回事务内的 `*gorm.DB`：

```go
type User struct {
    gorm.Model            // ID / CreatedAt / UpdatedAt / DeletedAt（软删除）
    Name string
    Age  int
}

// 自动建表（表名带 database.prefix，GORM 默认复数命名：User -> users）
err := db.Gorm().WithContext(ctx).AutoMigrate(&User{})

// 钩子、软删除、GORM 关联（HasMany / BelongsTo / Preload）等能力均可直接使用
err = db.Gorm().WithContext(ctx).Create(&User{Name: "alice"}).Error
var users []User
err = db.Gorm().WithContext(ctx).Where("age > ?", 18).Find(&users).Error
```

> [!TIP]
> 直接调用 `db.Gorm()` 的 SQL 同样会输出日志、受 `dryRun` 约束，并在启用链路追踪时自动生成 `gorm.*` Span（与 `Model` 的 `db.*` Span 不会重复）。

## 日志与调试

- `debug: true`：输出 `database.sql` 事件日志（Info 级别，走 logx，自动携带当前请求的 `request_id` / `trace_id`），包含耗时、SQL 与参数；
- `dryRun: true`：只打印 SQL 不执行，适合本地联调或检查生成的语句；
- 连接目标日志会脱敏（不包含密码）。
