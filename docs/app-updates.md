# 应用版本检查

Windows、飞牛和 Docker 正式版会先读取官网版本清单，读取失败时再尝试 [GitHub 官方版本清单](https://raw.githubusercontent.com/hazyshore/vrc-library/main/release-feed.json)。0.165.0 和 1.0.0 默认直接读取 GitHub 清单。登录后会自动检查，页面打开期间每小时检查，发现新版时弹窗展示该版本的更新内容。同一浏览器账号对同一平台版本只自动提示一次。「设置 → 关于 → 检查更新」可以随时查看。

Windows 桌面版和飞牛从 [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest) 下载对应安装包。Windows 起始页底部也能单独检查客户端版本，连接远程素材库时可在应用内分别查看客户端和服务端版本。升级 Windows 时关闭应用，把 ZIP 内的程序一并替换。飞牛从应用中心手动安装新版 FPK。

0.160.0 至 0.164.0 若已配置自定义版本源，会继续使用该地址。需要从旧版接收官方提示时，可在数据目录创建 `update-feed.url`，写入上方 GitHub 清单的地址，也可直接从发布页下载对应平台的新版完成首次迁移。

## 自定义版本源

将正式发布的版本写到一个 HTTPS 地址。可只列已发布的平台，`url` 为可选的下载页或发布页，版本号使用 `主版本.次版本.修订号`。`changes` 是随对应版本显示的可选纯文本条目数组。整份清单最多 16 KiB。

```json
{
  "desktop": { "version": "0.160.0", "url": "https://updates.example.com/windows" },
  "fnos": { "version": "0.160.0", "url": "https://updates.example.com/fnos", "changes": ["改进素材扫描进度提示"] },
  "docker": { "version": "0.160.0", "url": "https://updates.example.com/docker" }
}
```

可以在素材库的数据目录创建 `update-feed.url`，内容为一行清单地址。随 Windows ZIP 配发时，也可把该文件放在 `vrc-library-server.exe` 旁。`VRC_UPDATE_FEED_URL` 环境变量优先。留空配置文件可关闭服务端检查。自定义清单需要 Bearer 鉴权时，从服务端环境注入 `VRC_UPDATE_FEED_TOKEN`。版本源应直接返回 JSON。服务端会缓存成功结果 15 分钟，失败结果缓存 1 分钟。桌面起始页也会独立检查官方版本源。

## Docker 在线更新

官方镜像自 0.165.0 起自带更新启动器和官方公钥。使用 `restart: unless-stopped` 或 `restart: always`，并让容器用户可以在 `/data` 写入和执行文件。管理员在新版弹窗点击「更新并重启」后，素材库下载应用包，校验发布者签名和 SHA-256，再由 Docker 重启同一个容器。启动检查失败时自动切回上一版。暂存路径为 `/data/.app-update`。镜像内的系统依赖通过更换镜像更新。

使用 0.165.0 之前的旧镜像时，可先从发布页获取当前官方镜像，沿用原来的 `/data` 和 `/library` 挂载重建容器。之后可在应用内安装后续版本。

### 自定义部署

使用自定义签名更新源时，将发布者提供的 Ed25519 公钥设置为容器的 `VRC_DOCKER_UPDATE_PUBLIC_KEY`，并配置自定义 HTTPS 清单。旧镜像可通过 `compose.app-update.yaml` 挂载 `scripts/docker-app-start.sh` 和这些环境变量。

应用需先运行支持在线更新的版本。如果原镜像里的版本还没有在线更新，可以用下一节的手动挂载方式引导一次。启动时会优先使用在线安装成功的程序，其次使用手动挂载的程序，最后使用镜像内置程序。

使用原来的 Compose 项目名启用覆盖配置，保留 `/data` 和 `/library` 的原挂载。首次应用配置会重建容器，沿用已经安装的镜像。

```sh
docker compose -f compose.yaml -f compose.app-update.yaml up -d --no-build --pull never vrc-library
```

`/data` 必须允许容器用户写入和执行暂存程序。如果使用了不同的服务端口，在容器环境里设置 `VRC_DOCKER_UPDATE_HEALTH` 指向相应的回环地址（默认 `127.0.0.1:18891`）。

### 发布签名更新包

首次建立更新源时生成 Ed25519 密钥。正式发布沿用已内置公钥对应的私钥，以便现有容器继续验证后续更新包。

```sh
openssl genpkey -algorithm ED25519 -out docker-update-private.pem
openssl pkey -in docker-update-private.pem -pubout -outform DER | tail -c 32 | xxd -p -c 32
```

从对应源码版本导出应用后，用 Python 3.11+ 和 OpenSSL 3 构建签名更新包。URL 使用更新包的固定 HTTPS 地址，官方发布使用 GitHub 下的带版本下载链接。

```sh
docker build --platform linux/amd64 --target app-artifact \
  --output type=local,dest=./docker-app/1.0.0 .
python scripts/docker_update_release.py --input ./docker-app/1.0.0 \
  --version 1.0.0 --arch amd64 --key /path/to/docker-update-private.pem \
  --url https://github.com/hazyshore/vrc-library/releases/download/v1.0.0/vrc-library-app_1.0.0_linux-amd64.tar.gz \
  --output vrc-library-app_1.0.0_linux-amd64.tar.gz
```

发布 Windows ZIP、飞牛 FPK、Docker 镜像归档和签名应用包后，验证下载，再提交根目录 `release-feed.json`。更新平台条目的版本号时，从 `CHANGELOG.md` 取该版本适用于该平台的改动，逐条填入 `changes`。将签名脚本输出的 `docker` 条目并入清单，另填 `docker.url` 作为 Docker 镜像下载地址。只有地址、版本、架构和校验值均符合发布签名时才会显示「更新并重启」。

### 发布 Docker 镜像

用与 Git 标签对应的源码构建 Linux x86-64 镜像。镜像可发布到 Docker Hub，也可把压缩归档附在 GitHub Releases，供用户用 `docker load` 导入。

```sh
docker build --platform linux/amd64 -t vrc-library:1.0.0 .
docker tag vrc-library:1.0.0 hazyshore/vrc-library:1.0.0
docker login
docker push hazyshore/vrc-library:1.0.0
docker save vrc-library:1.0.0 | gzip > vrc-library_1.0.0_docker-linux-amd64.tar.gz
```

GitHub Releases 的签名应用包供已部署的容器在线更新。每次发布先确认镜像、应用包和校验文件可以下载，再更新版本清单。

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
