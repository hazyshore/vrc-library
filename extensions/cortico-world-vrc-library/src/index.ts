import type {WorldDefinition} from 'cortico/world.ts';
import {DEFAULTS,type LibraryConfig} from './config.ts';
import {LibraryWorld} from './world.ts';
import {TOOLS} from './model-text.ts';
const definition:WorldDefinition<LibraryConfig>={id:'vrclibrary',label:'VRC 素材库',defaults:()=>({...DEFAULTS}),create:ctx=>new LibraryWorld(ctx),describe:{tools:TOOLS,events:[]}};
export default definition;
