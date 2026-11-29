import {createHash} from 'node:crypto';
import {list,type LibraryConfig} from './config.ts';
import {row,text} from './protocol.ts';
export interface PermissionRow {conversation:string;label:string;watched:boolean;query:boolean;send:boolean}
const valid=/^(group|private):[1-9]\d{4,15}$/;
export function groupLabel(id:string, names?:Record<string,string>) {
  const name=names?.[id]?.replace(/[\p{Cc}\p{Cf}]/gu,'').trim().slice(0,120);
  return name && name!==id ? `${name}（${id}）` : `群聊 ${id}`;
}
/** Operator-only view over existing QQ roster and unchanged persisted allowlists. */
export class Permissions {
  constructor(private cfg:LibraryConfig,private persist:(patch:Partial<LibraryConfig>)=>void,private status:()=>{connected:boolean;conversations:string[];groupNames?:Record<string,string>}|undefined){}
  state(){
    const status=this.status(),watched=[...new Set(status?.conversations.filter(x=>valid.test(x))??[])],q=list(this.cfg.queryConversations),s=list(this.cfg.shareConversations);
    const ids=[...new Set([...watched,...q,...s])];if(ids.length>500)throw Error('名单过大，请管理员先检查 QQ 监听配置。');
    const rows:PermissionRow[]=ids.map(conversation=>{
      const [kind,id]=conversation.split(':');
      const label=!valid.test(conversation)?`旧名单：${conversation.slice(0,100)}`:kind==='group'?groupLabel(id,status?.groupNames):`私聊 ${id}`;
      return {conversation,label,watched:watched.includes(conversation),query:q.includes(conversation),send:s.includes(conversation)};
    });
    return {connected:status?.connected??false,qqAvailable:!!status,revision:createHash('sha256').update(JSON.stringify([this.cfg.queryConversations,this.cfg.shareConversations,[...watched].sort()])).digest('hex'),rows};
  }
  save(revision:unknown,changes:unknown){
    const current=this.state();if(text(revision,64,true)!==current.revision)throw Error('名单已变化，请刷新后重新勾选，避免覆盖其他修改。');
    if(!Array.isArray(changes)||changes.length>500)throw Error('权限修改格式无效。');
    const q=new Set(list(this.cfg.queryConversations)),s=new Set(list(this.cfg.shareConversations)),seen=new Set<string>();
    for(const value of changes){const c=row(value),id=text(c.conversation,256,true),old=current.rows.find(r=>r.conversation===id);
      if(!old||seen.has(id)||typeof c.query!=='boolean'||typeof c.send!=='boolean')throw Error('只能修改当前名单中的群或私聊。');seen.add(id);
      if(c.send&&!c.query)throw Error('可接收素材必须同时允许查询。');
      if(!old.watched&&((c.query&&!old.query)||(c.send&&!old.send)))throw Error('请先在 QQ 监听名单启用此会话，再开放素材库权限。');
      c.query?q.add(id):q.delete(id);c.send?s.add(id):s.delete(id);
    }
    if(changes.length)this.persist({queryConversations:[...q].join(','),shareConversations:[...s].join(',')});
    return this.state();
  }
}
