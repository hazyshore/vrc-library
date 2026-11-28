import {test} from 'node:test';
import assert from 'node:assert/strict';
import {mkdtempSync,readFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {resolve,join} from 'node:path';
import definition from '../src/index.ts';
import {dryMountWorld} from 'cortico/extensions/dry-mount.ts';
import {checkDescribe} from 'cortico/extensions/describe-export.ts';
import {parseExtensionManifest} from 'cortico/extensions/manifest.ts';
test('World API 6 manifest, native config, prompts and exported tool description mount together',async()=>{
 const options={packageDir:resolve('.'),scratchDir:mkdtempSync(join(tmpdir(),'vrc-contract-')),hasWebUiClient:true,repoRoot:resolve('../Coopanion/vendor/cortico'),takenToolNames:new Map<string,string>()};
 assert.equal(parseExtensionManifest(JSON.parse(readFileSync('package.json','utf8')),'en').ok,true);
 assert.deepEqual((await dryMountWorld(definition,options)).failures,[]);assert.deepEqual((await checkDescribe('world',definition,'describe.json',options)).failures,[]);
});
