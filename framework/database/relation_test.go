package database

import (
	"context"
	"testing"
)

func setupRelationDB(t *testing.T) *DB {
	t.Helper()
	db := newSQLite(t)
	ctx := context.Background()
	stmts := []string{
		`CREATE TABLE companies (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, company_id INTEGER)`,
		`CREATE TABLE orders (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, amount INTEGER)`,
		`CREATE TABLE profiles (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, bio TEXT)`,
		`CREATE TABLE roles (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`,
		`CREATE TABLE user_role (user_id INTEGER, role_id INTEGER)`,
		`INSERT INTO companies (id, name) VALUES (1, 'gt'), (2, 'acme')`,
		`INSERT INTO users (id, name, company_id) VALUES (1, 'alice', 1), (2, 'bob', 2), (3, 'carol', NULL)`,
		`INSERT INTO orders (id, user_id, amount) VALUES (1, 1, 100), (2, 1, 200), (3, 2, 50)`,
		`INSERT INTO profiles (id, user_id, bio) VALUES (1, 1, 'alice bio')`,
		`INSERT INTO roles (id, name) VALUES (1, 'admin'), (2, 'dev'), (3, 'ops')`,
		`INSERT INTO user_role (user_id, role_id) VALUES (1, 1), (1, 2), (2, 2)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(ctx, stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	return db
}

func TestModelHasManyAndHasOne(t *testing.T) {
	db := setupRelationDB(t)
	records, err := db.Model("users").OrderAsc("id").
		HasMany("orders", "user_id").
		HasOne("profiles", "user_id").
		All()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("users = %d", len(records))
	}
	aliceOrders, ok := records[0]["orders"].(Records)
	if !ok || len(aliceOrders) != 2 {
		t.Fatalf("alice orders = %#v", records[0]["orders"])
	}
	if bobOrders, ok := records[1]["orders"].(Records); !ok || len(bobOrders) != 1 {
		t.Fatalf("bob orders = %#v", records[1]["orders"])
	}
	if carolOrders, ok := records[2]["orders"].(Records); !ok || len(carolOrders) != 0 {
		t.Fatalf("carol orders = %#v", records[2]["orders"])
	}

	aliceProfile, ok := records[0]["profiles"].(Record)
	if !ok || aliceProfile.String("bio") != "alice bio" {
		t.Fatalf("alice profile = %#v", records[0]["profiles"])
	}
	if records[1]["profiles"] != nil {
		t.Fatalf("bob profile 应为 nil，得到 %#v", records[1]["profiles"])
	}
}

func TestModelBelongsTo(t *testing.T) {
	db := setupRelationDB(t)
	orders, err := db.Model("orders").OrderAsc("id").BelongsTo("users", "user_id").All()
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 3 {
		t.Fatalf("orders = %d", len(orders))
	}
	owner, ok := orders[0]["users"].(Record)
	if !ok || owner.String("name") != "alice" {
		t.Fatalf("order1 user = %#v", orders[0]["users"])
	}
	owner3, ok := orders[2]["users"].(Record)
	if !ok || owner3.String("name") != "bob" {
		t.Fatalf("order3 user = %#v", orders[2]["users"])
	}
}

func TestModelBelongsToMany(t *testing.T) {
	db := setupRelationDB(t)
	users, err := db.Model("users").OrderAsc("id").
		BelongsToMany("roles", "user_role", "user_id", "role_id", "id", "id").
		All()
	if err != nil {
		t.Fatal(err)
	}
	aliceRoles, ok := users[0]["roles"].(Records)
	if !ok || len(aliceRoles) != 2 {
		t.Fatalf("alice roles = %#v", users[0]["roles"])
	}
	names := map[string]bool{}
	for _, role := range aliceRoles {
		names[role.String("name")] = true
	}
	if !names["admin"] || !names["dev"] {
		t.Fatalf("alice role names = %v", names)
	}
	if bobRoles, ok := users[1]["roles"].(Records); !ok || len(bobRoles) != 1 || bobRoles[0].String("name") != "dev" {
		t.Fatalf("bob roles = %#v", users[1]["roles"])
	}
	if carolRoles, ok := users[2]["roles"].(Records); !ok || len(carolRoles) != 0 {
		t.Fatalf("carol roles = %#v", users[2]["roles"])
	}
}

type relOrder struct {
	ID     int64 `db:"id"`
	UserID int64 `db:"user_id"`
	Amount int   `db:"amount"`
}

type relUserWithOrders struct {
	ID     int64      `db:"id"`
	Name   string     `db:"name"`
	Orders []relOrder `db:"orders"`
}

func TestModelScanWithExplicitRelations(t *testing.T) {
	db := setupRelationDB(t)
	var users []relUserWithOrders
	if err := db.Model("users").OrderAsc("id").HasMany("orders", "user_id").Scan(&users); err != nil {
		t.Fatal(err)
	}
	if len(users) != 3 {
		t.Fatalf("users = %+v", users)
	}
	if users[0].Name != "alice" || len(users[0].Orders) != 2 {
		t.Fatalf("alice = %+v", users[0])
	}
	if users[1].Name != "bob" || len(users[1].Orders) != 1 || users[1].Orders[0].Amount != 50 {
		t.Fatalf("bob = %+v", users[1])
	}
	if users[2].Name != "carol" || len(users[2].Orders) != 0 {
		t.Fatalf("carol = %+v", users[2])
	}
}

type tagOrder struct {
	ID     int64 `db:"id"`
	UserID int64 `db:"user_id"`
	Amount int   `db:"amount"`
}

type tagProfile struct {
	ID     int64  `db:"id"`
	UserID int64  `db:"user_id"`
	Bio    string `db:"bio"`
}

type tagCompany struct {
	ID   int64  `db:"id"`
	Name string `db:"name"`
}

type tagUser struct {
	ID        int64       `db:"id"`
	Name      string      `db:"name"`
	CompanyID *int64      `db:"company_id"`
	Orders    []tagOrder  `orm:"with:user_id"`
	Profile   *tagProfile `orm:"with:user_id,table:profiles"`
	Company   *tagCompany `orm:"with:id=company_id,table:companies"`
}

func TestModelWithAllTagRelations(t *testing.T) {
	db := setupRelationDB(t)
	var users []tagUser
	if err := db.Model("users").OrderAsc("id").WithAll().Scan(&users); err != nil {
		t.Fatal(err)
	}
	if len(users) != 3 {
		t.Fatalf("users = %+v", users)
	}
	alice := users[0]
	if alice.Name != "alice" || len(alice.Orders) != 2 || alice.Profile == nil || alice.Profile.Bio != "alice bio" {
		t.Fatalf("alice = %+v", alice)
	}
	if alice.Company == nil || alice.Company.Name != "gt" {
		t.Fatalf("alice company = %+v", alice.Company)
	}
	bob := users[1]
	if len(bob.Orders) != 1 || bob.Profile != nil || bob.Company == nil || bob.Company.Name != "acme" {
		t.Fatalf("bob = %+v", bob)
	}
	carol := users[2]
	if len(carol.Orders) != 0 || carol.Profile != nil || carol.Company != nil || carol.CompanyID != nil {
		t.Fatalf("carol = %+v", carol)
	}
}

func TestModelWithSelectedRelations(t *testing.T) {
	db := setupRelationDB(t)
	var users []tagUser
	if err := db.Model("users").OrderAsc("id").With("Orders").Scan(&users); err != nil {
		t.Fatal(err)
	}
	if len(users) != 3 || len(users[0].Orders) != 2 {
		t.Fatalf("users = %+v", users)
	}
	if users[0].Profile != nil || users[0].Company != nil {
		t.Fatalf("With(\"Orders\") 不应加载其它关联: %+v", users[0])
	}

	// 单条记录 + With。
	var one tagUser
	if err := db.Model("users").Where("id", 1).With("Orders", "Company").Scan(&one); err != nil {
		t.Fatal(err)
	}
	if one.Name != "alice" || len(one.Orders) != 2 || one.Company == nil || one.Company.Name != "gt" || one.Profile != nil {
		t.Fatalf("one = %+v", one)
	}

	// 未定义的关联名应报错。
	var bad []tagUser
	if err := db.Model("users").With("Missing").Scan(&bad); err == nil {
		t.Fatal("With 未定义关联应报错")
	}

	// With/WithAll 只能配合 Scan 使用。
	if _, err := db.Model("users").With("Orders").All(); err == nil {
		t.Fatal("With 配合 All 应报错")
	}
	if _, err := db.Model("users").WithAll().One(); err == nil {
		t.Fatal("WithAll 配合 One 应报错")
	}
}

func TestModelRelationInvalidIdentifiers(t *testing.T) {
	db := setupRelationDB(t)
	cases := []func() *Model{
		func() *Model { return db.Model("users").HasMany("orders;drop", "user_id") },
		func() *Model { return db.Model("users").HasMany("orders", "user_id;drop") },
		func() *Model { return db.Model("users").HasOne("profiles", "user_id", "id;drop") },
		func() *Model { return db.Model("orders").BelongsTo("users", "user_id;drop") },
		func() *Model {
			return db.Model("users").BelongsToMany("roles", "user_role;drop", "user_id", "role_id", "id", "id")
		},
		func() *Model {
			return db.Model("users").BelongsToMany("roles", "user_role", "user_id;drop", "role_id", "id", "id")
		},
	}
	for i, build := range cases {
		if _, err := build().All(); err == nil {
			t.Errorf("case %d: 非法标识符应报错", i)
		}
	}
}

type ptrSliceUser struct {
	ID     int64       `db:"id"`
	Orders *[]relOrder `orm:"with:user_id"`
}

func TestModelWithEdgeCases(t *testing.T) {
	db := setupRelationDB(t)
	// 重复 With 名称不应报错。
	var users []tagUser
	if err := db.Model("users").OrderAsc("id").With("Orders", "Orders").Scan(&users); err != nil {
		t.Fatalf("duplicate With: %v", err)
	}
	if len(users) != 3 || len(users[0].Orders) != 2 {
		t.Fatalf("users = %+v", users)
	}
	// 关联字段为切片指针时也能填充。
	var ptrs []ptrSliceUser
	if err := db.Model("users").OrderAsc("id").With("Orders").Scan(&ptrs); err != nil {
		t.Fatalf("pointer slice relation: %v", err)
	}
	if len(ptrs) != 3 || ptrs[0].Orders == nil || len(*ptrs[0].Orders) != 2 || ptrs[2].Orders == nil || len(*ptrs[2].Orders) != 0 {
		t.Fatalf("ptrs = %+v", ptrs)
	}
}
