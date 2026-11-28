import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import type { WorldHost } from 'cortico/core/types.ts';
import { coverReader, CoverReadError } from '../src/cover-reader.ts';

test('cover reader sends a visual Responses message and accepts wrapped JSON or normal response blocks', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'vrc-cover-reader-'));
  const signal = new AbortController().signal;
  const host = () => ({ modelFacts: { accepts: () => true }, reportUsage() {} }) as unknown as WorldHost;
  await writeFile(join(dir, 'config.json'), JSON.stringify({ activeProvider: 'fixture', providers: {
    fixture: { kind: 'coo', baseUrl: 'https://api.deepseek.com', spec: { model: 'deepseek-flash' } },
  } }));
  const download = async (_url: string, file: string) => {
    await writeFile(file, Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]));
    return { bytes: 8, mime: 'image/png' };
  };
  try {
    let result = Response.json({ output_text: '识别结果如下\n```json\n{"titles":["Pixel Holy Halo"]}\n```' });
    const read = coverReader(dir, host, download, async (url, init) => {
      assert.equal(String(url), 'https://api.deepseek.com/responses');
      const body = JSON.parse(String(init?.body));
      assert.equal(body.input[0].type, 'message');
      assert.equal(body.input[0].content[1].type, 'input_image');
      assert.match(body.input[0].content[1].image_url, /^data:image\/png;base64,/);
      assert.equal(body.reasoning.effort, 'none');
      return result;
    });
    assert.deepEqual(await read('https://fixture.invalid/opaque', signal), ['Pixel Holy Halo']);
    result = Response.json({ output: [{ content: [{ type: 'output_text', text: '{"titles":[]}' }] }] });
    assert.deepEqual(await read('https://fixture.invalid/opaque', signal), []);
    result = new Response('provider details', { status: 429 });
    await assert.rejects(read('https://fixture.invalid/opaque', signal),
      (e: unknown) => e instanceof CoverReadError && e.stage === 'model' && e.status === 429);
    result = Response.json({ output_text: 'unstructured response' });
    await assert.rejects(read('https://fixture.invalid/opaque', signal),
      (e: unknown) => e instanceof CoverReadError && e.stage === 'output');
    const broken = coverReader(dir, host, async () => { throw Error('private media URL'); });
    await assert.rejects(broken('https://fixture.invalid/opaque', signal),
      (e: unknown) => e instanceof CoverReadError && e.stage === 'download');
  } finally {
    await rm(dir, { force: true, recursive: true });
  }
});
