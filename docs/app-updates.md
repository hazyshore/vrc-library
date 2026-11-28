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

## Docker 在线更新

管理员在新版弹窗点击「更新并重启」，素材库会从版本清单下载应用包，验证发布者签名及 SHA-256，再由 Docker 重新启动同一个容器。若新版没能通过启动检查，启动脚本会切回上一版。安装包暂存于 `/data/.app-update`，原来的素材目录仍由 `/library` 提供。提示期或更新进行中均可关闭弹窗。

### 部署端启用一次

把 `compose.app-update.yaml` 和 `scripts/docker-app-start.sh` 放到原 Compose 项目内的对应位置。将发布者提供的 Ed25519 公钥十六进制字符串写入 Compose 的 `.env` 文件，变量名为 `VRC_DOCKER_UPDATE_PUBLIC_KEY`，并配置前文的 HTTPS 清单。

应用需先运行支持在线更新的版本。如果原镜像里的版本还没有在线更新，可以用下一节的手动挂载方式引导一次。启动时会优先使用在线安装成功的程序，其次使用手动挂载的程序，最后使用镜像内置程序。

使用原来的 Compose 项目名启用覆盖配置，保留 `/data` 和 `/library` 的原挂载。首次应用配置会重建容器，沿用已经安装的镜像。

```sh
docker compose -f compose.yaml -f compose.app-update.yaml up -d --no-build --pull never vrc-library
```

`/data` 必须允许容器用户写入和执行暂存程序。如果使用了不同的服务端口，在容器环境里设置 `VRC_DOCKER_UPDATE_HEALTH` 指向相应的回环地址（默认 `127.0.0.1:18891`）。

### 发布签名更新包

发布者只需在发布机器上生成一次 Ed25519 密钥。私钥用于签名并由发布者保管，容器只需要公钥。

```sh
openssl genpkey -algorithm ED25519 -out docker-update-private.pem
openssl pkey -in docker-update-private.pem -pubout -outform DER | tail -c 32 | xxd -p -c 32
```

从对应源码版本导出应用后，用 Python 3.11+ 和 OpenSSL 3 构建签名更新包。以下以 `0.161.0` 为例，URL 设为更新包最终提供下载的 HTTPS 地址。

```sh
docker build --platform linux/amd64 --target app-artifact \
  --output type=local,dest=./docker-app/0.161.0 .
python scripts/docker_update_release.py --input ./docker-app/0.161.0 \
  --version 0.161.0 --arch amd64 --key docker-update-private.pem \
  --url https://updates.example.com/vrc-library-0.161.0-linux-amd64.tar.gz \
  --output vrc-library-0.161.0-linux-amd64.tar.gz
```

上传生成的 `.tar.gz`，再把脚本输出的 `docker` 条目并入现有版本清单，原来的 Windows 和飞牛条目可以继续使用。清单条目可另填 `docker.url` 作为常规下载页。只有地址、版本、架构和校验值均符合发布签名时才会显示「更新并重启」。

## Docker 手动挂载程序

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

纯手动挂载的部署可以更换 `current` 指向，再运行 `docker compose -f compose.yaml -f compose.app-update.yaml restart vrc-library`。已经确认的在线版本由 `/data/.app-update/current` 指定。若要恢复手动挂载方式，在容器停止时把该记录改名备份，再启动容器。基础系统或镜像内依赖的更新继续使用镜像升级流程。
