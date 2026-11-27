#!/bin/bash
echo "测试交互式模式..."
echo -e "SQL文件\ntest.sql\n\n\n\n" | ./mooth repogen 2>&1 | grep -A5 -B5 "可用的数据库选项"
