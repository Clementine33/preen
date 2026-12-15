# Windows 变化信号可能让整库扫描取代单作品扫描

Status: needs-info — 2026-12-15

关联决策：[ADR 0022](../adr/0022-automatic-scan-never-wakes-storage.md)（去抖与范围）

## 问题

自动扫描应当只扫变化所在的 Work Root。Windows 监听（`watch_windows.go`、`watch_records.go`）把每条变化记录都归到所指条目的父目录，并订阅了 `FILE_NOTIFY_CHANGE_LAST_WRITE`。

往 `Artist/RJ1` 写入文件时，Windows 可能额外报告目录 `Artist/RJ1` 自身被修改。这条记录的父目录是分类目录 `Artist`，不在任何已知 Work Root 内，于是退回整库扫描。作品直接位于库根下时同理，父目录是库根。

影响只在性能：库存结果仍正确，但每批变化都可能触发一次整库普通扫描。

## 现有证据

- 由代码和 `fsnotify` 对同一 Windows 调用的测试数据推断，尚未在 Windows 上复现。
- `TestWindowsWatchSubtree` 只等待预期信号，会忽略多余信号，因此发现不了此问题。

## 下一步

- [ ] 在 `TestWindowsWatchSubtree` 中断言写入 `a\b\song` 不会发出 `a` 的信号，由 Windows CI 确认或否定
- [ ] 若确认：跳过动作为「修改」且路径是库存已知目录的记录。`Watch` 已收到库存目录列表，Windows 端目前忽略它
- [ ] 不以访问磁盘的方式判断条目是否为目录，避免唤醒休眠盘
- [ ] 新建、删除、改名仍照常标记父目录
