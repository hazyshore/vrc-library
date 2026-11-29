import type {ConfigGroup,ConfigProperty} from 'cortico/core/types.ts';
export interface LibraryConfig {
  enabled:boolean; baseUrl:string; allowHttp:boolean;
  queryConversations:string; shareConversations:string; shareUsers:string;
  sharingEnabled:boolean; fileEnabled:boolean; spellEnabled:boolean; maxFileMiB:number;
  inboxEnabled:boolean; inboxGroups:string; inboxDirectory:string;
  inboxWindowMinutes:number; inboxMaxFileMiB:number; inboxQuotaGiB:number;
  inboxCheckBooth:boolean; inboxNotify:boolean;
}
export const DEFAULTS:LibraryConfig={enabled:false,baseUrl:'',allowHttp:false,
  queryConversations:'',shareConversations:'',shareUsers:'',sharingEnabled:false,fileEnabled:false,spellEnabled:false,maxFileMiB:100,
  inboxEnabled:false,inboxGroups:'',inboxDirectory:'',inboxWindowMinutes:10,inboxMaxFileMiB:2048,inboxQuotaGiB:20,
  inboxCheckBooth:true,inboxNotify:true};
export function configGroup():ConfigGroup {
  const fields:Record<string,ConfigProperty>={
    baseUrl:{type:'string',title:'素材库服务地址',description:'Coopanion 容器可访问的地址，例如 http://192.168.1.20:18891/。需素材库实现配套机器人 API；127.0.0.1 通常指容器自己。'},
    allowHttp:{type:'boolean',title:'允许可信内网 HTTP',description:'只在隔离内网中开启；HTTP 会明文传输接口凭据。文件由 NapCat 从同一内网服务取回，不给聊天对象发送下载地址。'},
    shareUsers:{type:'string',title:'允许在私聊中索取素材的 QQ 用户',description:'填写 QQ 号，用逗号或换行分隔。留空时关闭私聊索取。在「QQ 权限」勾选群的「可接收素材」后，全体群成员均可在该群内索取。'},
    sharingEnabled:{type:'boolean',title:'允许提供素材',description:'总开关。文件和咒语分别控制；两种方式均需会话授权和素材库的逐项分享许可。'},
    fileEnabled:{type:'boolean',title:'允许发送 QQ 文件',description:'还需开启上面的分享开关并更新配套 QQ economy.7。通过现有 NapCat 通道发送，不单独登录。'},
    spellEnabled:{type:'boolean',title:'允许通过 QQ 提供魔法咒语',description:'需要配套 QQ economy.10 和素材库 spell 能力。仅明确索取时生成；访客登录素材库兑换后获得单个素材 7 天下载权限，可见范围仍由素材库检查。'},
    maxFileMiB:{type:'integer',title:'单次素材大小上限（MiB）',minimum:1,maximum:1024},
    inboxEnabled:{type:'boolean',title:'自动保存 QQ 群素材',description:'仅接收下方指定并已监听的群。收件详情在「群素材收件」查看。'},
    inboxGroups:{type:'string',title:'允许收件的 QQ 群号',description:'逗号或换行分隔，留空时不收件。群聊插件管理也须允许 VRC 素材库。'},
    inboxDirectory:{type:'string',title:'群素材保存目录',description:'填写 Coopanion 进程可写的绝对路径；留空使用私有数据目录。需要素材库检索时，可选择已挂载的素材库分类目录。'},
    inboxWindowMinutes:{type:'integer',title:'同一人图片与压缩包配对窗口（分钟）',minimum:1,maximum:30},
    inboxMaxFileMiB:{type:'integer',title:'群收件单包上限（MiB）',minimum:1,maximum:8192},
    inboxQuotaGiB:{type:'integer',title:'群收件目录容量上限（GiB）',minimum:1,maximum:2048},
    inboxCheckBooth:{type:'boolean',title:'入库前查 BOOTH 同号素材',description:'识别到商品号时查询已索引的可见素材。查到同号也照常入库。'},
    inboxNotify:{type:'boolean',title:'在来源群回复入库结果',description:'搬运服务确认文件已进入主库目录后，向来源群发送一次回执。'},
  };
  return {id:'world:vrclibrary',owner:'world:vrclibrary',schema:{type:'object',title:'VRC 素材库',description:'群和私聊的查询／接收权限，请到「QQ 权限」页勾选，不需要填写特殊格式。',properties:Object.fromEntries(Object.entries(fields).map(([k,v])=>['worlds.vrclibrary.'+k,{...v,'x-hot':true}]))}};
}
export function list(value:string):string[]{return [...new Set(value.split(/[,，;；\s]+/).filter(Boolean))];}
