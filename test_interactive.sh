#!/bin/bash
# 创建一个临时文件来模拟用户输入
cat > input.txt << 'INPUT'
SQL文件
test.sql
platform
user,order
y
INPUT

# 运行命令并输入模拟数据
cat input.txt | ./mooth repogen
