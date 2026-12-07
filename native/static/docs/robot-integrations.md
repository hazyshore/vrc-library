# 机器人接入指南

QQ、Discord、Telegram 或自定义机器人都可以通过 HTTP 查素材、核对 BOOTH 商品，并按授权创建文件票据或魔法咒语。素材库提供数据和权限校验，机器人负责收消息、识别会话并在自己的平台回复。

只查询时使用查询凭据，回复优先附官方商品页。发送文件、预览图、票据或咒语前，请确认该内容与接收对象都在授权范围内。 [使用边界与免责声明](usage-notice.md)

## 在素材库创建凭据

1. 以管理员身份进入「设置 → 连接与集成 → 机器人接入」，为机器人创建专用 Token，选择它绑定的素材库账号。
2. 只查询素材时勾选「查素材」。需要库统计、免费商品查询、分享或入库时，再分别增加对应权限。
3. 将生成的 Token 存入机器人的秘密配置。填写机器人能访问的素材库地址，若部署在子路径下，保留子路径和末尾的斜杠。
4. 用 `GET api/bot/v1/info` 验证连接，再尝试搜索。传入格式和权限见 [HTTP API 文档](bot-api.md)。

## 选择接入方式

| 平台 | 怎样对接 |
| --- | --- |
| QQ | 可安装并修改项目中的 Coopanion 插件，通过兼容 QQ World 和 NapCat 收发消息或文件。见 [Coopanion / QQ 接入](qq-robot.md)。 |
| Discord | 在现有 Discord 机器人中实现查询命令。需要发文件时，由机器人取回素材库的短期票据文件，再作为频道附件上传。见 [Discord 消息与附件接口](https://docs.discord.com/developers/resources/message#create-message)。 |
| Telegram | 在现有 Telegram 机器人中处理查询。需要发文件时，由机器人取回文件，再通过 Bot API 的 `sendDocument` 上传。见 [Telegram 文件发送接口](https://core.telegram.org/bots/api#senddocument)。 |
| 其他平台 | 让适配器处理收发消息，通过相同的 API 查询和取文件。填写该平台的小写标识，例如 `matrix`。 |

每个机器人可以使用单独的 Token，便于按用途授予权限和单独撤销。机器人拿到 Token 后，应自行核对当前的发送者、目标会话和发送意图。服务端记录平台标签和会话标识，素材权限由 Token 及其绑定账号决定。

需要测试文件分享时，请使用自己创作或获准分享的测试文件。创建票据时用 `maxBytes` 指定当前平台和目标会话的附件上限。由机器人自己读取 `deliveryUrl`，完成平台上传后再向用户确认。素材库票据和平台 Bot Token 分别保存。
