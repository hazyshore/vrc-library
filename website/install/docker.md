# Docker 部署

在 Linux x86-64 主机上准备 Docker 和 Docker Compose。可以使用发布镜像，也可以从源码构建。

## 使用发布镜像

从 GitHub Releases 下载对应版本的 `compose.release.yaml`，确认目录挂载、运行账号和管理员初始化方式后，选择一个镜像仓库拉取。以下以 `1.0.6` 为例。[GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest) · [Docker Hub](https://hub.docker.com/r/hazyshore/vrc-library) · [GitHub Packages](https://github.com/hazyshore/vrc-library/pkgs/container/vrc-library)

```sh
docker pull hazyshore/vrc-library:1.0.6
VRC_IMAGE=hazyshore/vrc-library:1.0.6 docker compose -f compose.release.yaml up -d
```

也可从 GitHub Container Registry（GHCR）拉取同一镜像。

```sh
docker pull ghcr.io/hazyshore/vrc-library:1.0.6
VRC_IMAGE=ghcr.io/hazyshore/vrc-library:1.0.6 docker compose -f compose.release.yaml up -d
```

离线安装时，从同一 GitHub 发布页下载 `vrc-library_<版本>_docker-linux-amd64.tar.gz` 并导入镜像。文件名中的 `<版本>` 换成实际版本号。

```sh
docker load -i 'vrc-library_<版本>_docker-linux-amd64.tar.gz'
docker compose -f compose.release.yaml up -d
```

已有 Docker 部署保留原 `/data` 和 `/library` 挂载及 Compose 项目名。登录后，管理员可从「设置 → 关于」检查和安装后续的应用更新。

## 完整的 compose.yaml

从源码构建时使用仓库根目录的 `compose.yaml` 和 `Dockerfile`。下面的代码块可以复制。

<<< ../../compose.yaml

| 配置项 | 含义 |
| --- | --- |
| `build: .` | 使用当前目录的 Dockerfile 和源码构建镜像。 |
| `image: vrc-library:local` | 给本地构建的镜像命名。 |
| `restart: unless-stopped` | Docker 重启后恢复此服务，手动停止的容器除外。 |
| `user` | 容器进程使用的数字 UID 和 GID，默认都是 `10001`。 |
| `ports` | 冒号左边是宿主机端口，右边是容器端口。容器内使用 `18891`。 |
| `volumes` | 每行冒号左边是宿主机路径，右边是容器内路径。以 `./` 开头的目录在 Compose 文件旁。 |

## 用 .env 修改端口和运行账号

如果默认值符合需求，直接使用上面的配置即可。需要改端口或运行账号时，在 `compose.yaml` 同目录创建 `.env`。下面示例把浏览器访问端口改为 `18892`，并使用 UID/GID 为 `1000:1000` 的宿主机账号。

```dotenv
VRC_PORT=18892
VRC_UID=1000
VRC_GID=1000
```

用 `id <宿主机用户名>` 查看该账号的实际 UID 和 GID，再填入 `.env`。修改宿主机端口后，浏览器使用新的端口，Compose 映射右侧继续使用 `18891`。已有部署修改 `.env` 或挂载后，运行 `docker compose up -d` 应用配置。

## 挂载素材和数据目录

默认把项目下的 `./docker-library` 挂载到 `/library`，把 `./docker-data` 挂载到 `/data`。已有 NAS 素材目录时，可以参照下面的示例，把 `services.vrc-library.volumes` 改为实际的绝对路径。

```yaml
    volumes:
      - /srv/vrc-library/data:/data
      - /mnt/nas/vrchat-assets:/library:ro
```

| 容器目录 | 内容 | 宿主机目录权限 |
| --- | --- | --- |
| `/library` | 素材文件。 | 容器账号要能进入并读取目录。挂载尾部的 `:ro` 表示只读。需要上传、移动、删除或写回 BOOTH 资料时，去掉 `:ro` 并给容器账号写权限。 |
| `/data` | 应用设置、账号和运行数据。 | 容器账号要能读写。重建容器时继续挂载同一个宿主机数据目录。 |

启动前在宿主机创建或确认两个目录，并核对它们的权限与 `user` 一致。使用默认目录时，可以用 `ls -ldn ./docker-data ./docker-library` 查看属主和属组的数字 ID。

## 初始化管理员

首次启动前，在映射到 `/data` 的宿主机目录里创建 `admin-handoff`。用默认挂载时，文件路径是 `./docker-data/admin-handoff`。按下面的格式，第一行写实际的管理员用户名，第二行写密码。

```text
你的管理员用户名
你的管理员密码
```

把文件属主设为容器运行账号，权限设为 `0600`，并让该账号能写入所在的数据目录。服务读到文件后会尝试移除它。

## 启动并访问

```sh
docker compose config
docker compose up -d --build
docker compose ps
```

第一条命令用于查看展开后的配置，可以核对端口、运行账号和挂载路径。服务启动后，在同一局域网打开宿主机的素材库端口。例如宿主机地址为 `192.168.1.20` 时，默认访问 `http://192.168.1.20:18891`，再用刚创建的管理员账号登录。

## 启用百度网盘自动下载（可选）

把与容器系统和架构匹配、具备执行权限的 Linux `bdpan` 文件放在 Compose 文件旁。保留已有的素材和数据挂载，按下面的示例在服务的 `volumes` 中加上只读的工具挂载，再加入 `environment`。

```yaml
    volumes:
      - ./docker-data:/data
      - ./docker-library:/library
      - ./bdpan:/opt/bdpan/bdpan:ro
    environment:
      VRC_BDPAN_BIN: /opt/bdpan/bdpan
      VRC_BDPAN_CONFIG_DIR: /data/bdpan
```

如已自定义两个目录，保留改过的路径。工具授权配置写入 `/data/bdpan`，随数据目录持久化。重新应用 Compose 后，按[百度网盘导入教程](../guide/baidu-netdisk.md#首次启用自动导入)在应用里完成授权。

## 部署排查

| 遇到的问题 | 检查方式 |
| --- | --- |
| 宿主机端口占用 | 在 `.env` 换一个 `VRC_PORT`，重新运行 `docker compose up -d`。 |
| 登录不了或管理员未创建 | 查看 `docker compose logs --tail 100 vrc-library`，核对 `admin-handoff` 的所在目录、两行内容及文件权限。 |
| 登录后素材目录为空 | 用 `docker compose config` 核对挂载源，确认文件确实在该目录下，且容器的 UID/GID 可以读取。 |
| 可以浏览但无法上传 | 检查 `/library` 的挂载有无 `:ro`，以及容器账号和素材库用户是否具备写入权限。 |

[查看 Docker 更新方式](../guide/app-updates.md#docker-在线更新)
