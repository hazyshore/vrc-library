const path=require('node:path');
const fs=require('node:fs');
const {packager}=require('@electron/packager');
(async()=>{
  const version=require('./package.json').version;
  const root=path.resolve(__dirname,'..');
  const dirs=await packager({dir:__dirname,name:'VRC-Library-Desktop',appVersion:version,platform:'win32',arch:'x64',out:path.join(root,'dist','desktop-'+version),overwrite:true,asar:true,prune:true,ignore:[/^\/test(?:\/|$)/,/^\/package\.cjs$/,/^\/README\.md$/],win32metadata:{ProductName:'VRC 素材库',FileDescription:'VRC 素材库 · 原站浏览',CompanyName:'VRC Library'}});
  for(const dir of dirs){fs.writeFileSync(path.join(dir,'使用说明.txt'),'VRC 素材库桌面客户端 '+version+'\r\n\r\n双击 VRC-Library-Desktop.exe。素材库与 BOOTH 账号需在客户端内自行登录。\r\n商店页面在本机加载；下载默认保存到电脑。NAS 入库请用素材库原有上传/下载功能。\r\n设置里可以修改 NAS 地址和电脑能访问的商店代理；NAS 的 127.0.0.1:7890 不能直接作为电脑代理。\r\n登录资料保存在本机用户目录，不复制已有浏览器 Cookie。\r\n');console.log(dir);}
})().catch(e=>{console.error(e);process.exit(1);});
