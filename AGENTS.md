# Kino 项目开发与运维说明

- 主宿主机与开发机：`nas`（源码 `/root/src/Kino`，运行目录 `/opt/kino`，端口 `127.0.0.1:18091`，前缀 `/kino/`）。
- 5 目录契约：`data/catalog/`（纳入整机冷备）、`data/media/`（独立 T7 rsync）、`data/trash/`、`data/cache/`、`data/uploads/`。禁止新增 `inbox/` 目录。
- 明确剔除功能：无剧集防剧透遮罩、无字幕进度截断、无返回 ServerPortal 链接。
- 全局 UI 规则：默认拦截 `Tab`/`Shift+Tab` 焦点切换并移除焦点轮廓，保留文本输入光标、选区、IME 合成、组合键与播放器快捷键。
- 部署：`make deploy` / `make rollback` / `make portal` / `make nginx`（调用 `/root/agent-config/skills/server-operations/scripts/deploy.sh`）。
