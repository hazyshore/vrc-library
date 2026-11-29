#!/bin/bash
# 把向导里填的管理员账号交给素材库：写进应用数据目录的一次性文件（权限 600），程序启动时读取、创建或重置管理员后立即删除。
# 不依赖飞牛之后启动时是否还把向导的值作为环境变量传进来。
PKGVAR="${TRIM_PKGVAR:-/var/apps/vrc-library/var}"
if [ -n "${wizard_admin_user:-}" ] && [ -n "${wizard_admin_password:-}" ]; then
    mkdir -p "$PKGVAR"
    (umask 077; printf '%s\n%s\n' "$wizard_admin_user" "$wizard_admin_password" > "$PKGVAR/admin-handoff")
fi
