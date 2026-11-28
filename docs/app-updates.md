# 应用版本检查

登录素材库后会检查一次版本。页面打开期间每小时检查，发现新版时弹窗提示。同一浏览器账号对同一平台版本只自动提示一次。「设置 → 关于 → 检查更新」可以随时查看。桌面应用连接远程素材库时，桌面客户端和服务端分别比较版本。

## 配置版本源

将正式发布的版本写到一个 HTTPS 地址。可只列已发布的平台，`url` 为可选的下载页或发布页，版本号使用 `主版本.次版本.修订号`。下面是一个格式示例。

```json
{
  "desktop": { "version": "0.160.0", "url": "https://updates.example.com/windows" },
  "fnos": { "version": "0.160.0", "url": "https://updates.example.com/fnos" },
  "docker": { "version": "0.160.0", "url": "https://updates.example.com/docker" }
}
```

可以在素材库的数据目录创建 `update-feed.url`，内容为一行清单地址。随 Windows ZIP 配发时，也可把该文件放在 `vrc-library-server.exe` 旁。`VRC_UPDATE_FEED_URL` 环境变量优先。清单需要 Bearer 鉴权时，从服务端环境注入 `VRC_UPDATE_FEED_TOKEN`。版本源应直接返回 JSON，使用最终地址。服务端会缓存成功结果 15 分钟，失败结果缓存 1 分钟。

把清单托管在与源码仓库独立的位置。安装包准备好后再更新清单，下载地址按发布对象设置对应的访问权限。

## Docker 只更新应用程序

现有镜像可以挂载 `compose.app-update.yaml` 提供的应用目录。启用覆盖配置时会重建一次容器，继续使用已经安装的镜像。以后替换挂载目录里的应用程序并重启容器即可。使用原有 Compose 项目名并保留 `/data` 和 `/library` 的原挂载。

在维护者机器上从已发布的源码版本导出 Linux x86-64 程序及其更新日志。以下以 `0.160.0` 为例。

```sh
docker build --platform linux/amd64 --target app-artifact \
  --output type=local,dest=./docker-app/0.160.0 .
```

将导出目录传到 Docker 宿主机，放到 `compose.yaml` 旁的 `docker-app/0.160.0`。在宿主机执行以下命令，确保程序文件可执行，并切换 `current` 链接。

```sh
chmod 755 docker-app/0.160.0/vrc-library
ln -sfn 0.160.0 docker-app/current
docker compose -f compose.yaml -f compose.app-update.yaml up -d --no-build --pull never vrc-library
```

以后更换 `current` 指向，再运行 `docker compose -f compose.yaml -f compose.app-update.yaml restart vrc-library`。保留上一版目录和更新前的应用数据备份，便于回退。容器在找不到可执行的覆盖程序时会启动镜像内置版本。需要更新基础系统或镜像内依赖时，仍使用镜像升级流程。
