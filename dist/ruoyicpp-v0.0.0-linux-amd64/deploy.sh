#!/bin/bash
set -e

echo "=== ruoyicpp Ops Panel 部署脚本 ==="

# 创建目录
echo "创建目录..."
sudo mkdir -p /www/wwwroot/ruoyi/bt
sudo mkdir -p /www/wwwroot/ruoyi/bt/logs

# 复制文件
echo "复制二进制和配置..."
sudo cp ruoyicpp /www/wwwroot/ruoyi/bt/
sudo cp config.json /www/wwwroot/ruoyi/bt/
sudo chmod +x /www/wwwroot/ruoyi/bt/ruoyicpp

# 复制 SQLCipher 动态库
if [ -f "libsqlcipher.so.1" ]; then
    echo "复制 SQLCipher 动态库..."
    sudo cp libsqlcipher.so.1 /www/wwwroot/ruoyi/bt/
fi

# 复制前端资源（如果未嵌入二进制）
if [ -d "web" ]; then
    echo "复制前端资源..."
    sudo cp -r web /www/wwwroot/ruoyi/bt/
fi

# 安装 systemd 服务
echo "安装 systemd 服务..."
sudo cp ruoyicpp-ops.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable ruoyicpp-ops

# 启动服务
echo "启动服务..."
sudo systemctl start ruoyicpp-ops

echo "=== 部署完成 ==="
echo "访问地址: http://服务器IP:7800"
echo "查看日志: sudo journalctl -u ruoyicpp-ops -f"
echo "日志目录: /www/wwwroot/ruoyi/bt/logs/"
