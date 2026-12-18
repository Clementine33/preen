# 作品详情页的手机布局：歌词不跟随，滚动区需要重新安排

Status: ready-for-human — 2026-12-18

范围：`/works/:rj` 在宽度 ≤768px 时的布局。下面的问题不单独修，随该页的移动端调整或重构一起处理。

## 问题

1. **LISTEN 不跟随播放。** 390×844 下，约第 9 句起当前句就在屏幕外，只能手动滚动。
2. **READ 的 60vh 高度没有生效。** 台本区实测高 2320px，而不是预期的 506px。

## 原因

- 手机上滚动的是 `.stage`（整页），`LeafLyrics.vue` 的自动跟随滚的是 `.lrc-scroll`。后者与全部歌词等高（80 句时 2902px），没有可滚的余地，`scrollTop` 始终为 0。
- `WorkDetailPage.vue` 的 `.stage.read :deep(.leaf-body) { height: 60vh }` 被 `WorkLeaf.vue` 中 `.leaf-body` 的 `flex: 1` 覆盖。

## 试过的做法

均在无头 Chrome 的模拟手机尺寸下测过，没有用真机，代码未提交。

### A. 歌词和台本固定 60vh，在区域内滚动

给 `.leaf-body` 加 `flex: none`。跟随正常，但页面和歌词区都能滚动，两个滚动区叠在一起，体验不好，**不采用**。

### B. 歌词和台本填满图片下方的剩余高度，页面不滚动

`WorkDetailPage.vue` 的手机媒体查询中，替换原来的 `.stage.read :deep(.leaf-body)` 规则：

    [data-dock] .stage:is(.read, .listen) { grid-template-rows: auto minmax(200px, 1fr); align-content: stretch; }
    .stage.listen :deep(.slot) { height: 34vw; }

同时删除 `LeafLyrics.vue` 的整个手机媒体查询。跟随逻辑不用改。

390px 宽、收起文件栏时的 LISTEN：

| 视口高度 | 歌词区高度 | 页面是否滚动 |
|---|---|---|
| 568px | 168px | 是，约 46px |
| 664px | 218px（约 6 行） | 否 |
| 844px | 398px | 否 |

代价和遗留：

- LISTEN 的大图从 215px 缩到 121px 高；
- 展开底部文件栏（占 50dvh）后，页面和歌词区仍会同时滚动；
- COLOPHON 仍是整页滚动，与另外两个模式不一致。

### C. 保留整页滚动，跟随时滚动 `.stage`

没有试。大图会随播放滚出屏幕，用户往上看图时又会被下一句拉回，需要另做“手动滚动后暂停跟随”。

## 决定

1. **三个舞台模式均维持单一滚动主区**：`<= 768px` 下切换为移动端专版（`WorkDetailMobile`），`画册` / `歌词` / `台本` 各自只保留一个可滚动主区，不做手机横屏双栏切换。
2. **听歌词时展开画册固定 `>= 180px`**：LISTEN 顶部画册区使用 `clamp(192px, 26dvh, 240px)`，图片居中完整缩放不裁切，并支持手动收起/展开。
3. **以底部拇指区 `<dialog>` 抽屉替代文件栏**：音轨（含格式与 LRC 配对）、文件浏览器与作品信息统一收进原生模态 `<dialog>` 抽屉（标签/关闭栏锚定在底部拇指区），由统一的三段式移动端 `PlayerBar` 控制播放与拉起抽屉。

## 验收

- [x] 播放时当前句始终在屏幕内，直到最后一句
- [x] 收起文件栏时，LISTEN 和 READ 只有一个滚动区（视口高 664px 与 844px）
- [x] 展开文件栏时的行为符合上面的决定（已由底部 `<dialog>` 抽屉取代内联文件栏）
- [ ] 在真机上确认滚动手感和大图尺寸
- [x] `e2e/lyrics-pane.spec.ts` 的手机检查改为验证以上行为
- [x] 桌面的两种停靠方式不变
