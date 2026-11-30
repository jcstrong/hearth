---
name: 问题报告
about: 报错、白屏、装不上、数据不对——用起来有哪里不对
title: "[Bug] "
labels: bug
---

> **安全漏洞请不要公开提交。** 未授权访问、信息泄露、可被利用的接口等问题，请按 [SECURITY.md](https://github.com/jcstrong/hearth/blob/main/SECURITY.md) 私下报告。

### 现象

发生了什么？你预期的结果是什么？

### 复现步骤

1.
2.
3.

### 环境

- Hearth 版本：（`hearth version` 的输出）
- 安装方式：一行安装脚本 / 源码构建 / 其他
- 机器：系统与 CPU 架构（`uname -sm`），例如 `Linux x86_64`；是不是 NAS 或容器
- 浏览器与设备（界面问题才需要）：桌面 / iPad / iPhone，浏览器及版本，是否以 PWA 方式打开
- 访问方式：本机 `127.0.0.1` / 局域网 / Tailscale

### 日志与诊断

`hearth doctor` 的输出、浏览器控制台的报错、服务日志（`journalctl --user -u hearth.service -n 100`）。

**请先去掉密钥、令牌、内网地址与设备名，再贴出来。**

### 截图或录屏

（可选）
