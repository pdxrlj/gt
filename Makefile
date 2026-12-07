.PHONY: build install test example clean

build:
	go build -o gt.exe ./cmd/gt

# 安装到 GOPATH/bin（若不在 PATH，请手动加入 C:\Users\pdxjun\go\bin）
install:
	go install ./cmd/gt

test:
	go test ./...

# 单文件特性总览：启动服务并自检全部特性
example:
	go run ./examples/tour

clean:
	rm -f gt.exe
