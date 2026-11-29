// Local Cubism models rendered with the official Cubism Web Framework.
import { CubismFramework } from '../../third_party/live2d/Framework/src/live2dcubismframework';
import { CubismUserModel } from '../../third_party/live2d/Framework/src/model/cubismusermodel';
import { CubismModelSettingJson } from '../../third_party/live2d/Framework/src/cubismmodelsettingjson';
import { CubismEyeBlink } from '../../third_party/live2d/Framework/src/effect/cubismeyeblink';
import { CubismMatrix44 } from '../../third_party/live2d/Framework/src/math/cubismmatrix44';
import { CubismShaderManager_WebGL } from '../../third_party/live2d/Framework/src/rendering/cubismshader_webgl';
import { ACubismMotion } from '../../third_party/live2d/Framework/src/motion/acubismmotion';
import { csmVector } from '../../third_party/live2d/Framework/src/type/csmvector';

// Offsets are fractions of each parameter's range, so they survive model updates.
const FACES: Record<string, Record<string, number>> = {
  smile: { EyeSmile: 1, MouthSmile_L: 1, MouthSmile_R: 1, ParamMouthForm: 1, ParamMouthOpenY: .45 },
  sad: { ParamMouthForm: -1, BrowInnerUp: 1, EyeSmile: -.4 },
  surprise: { ParamMouthOpenY: 1, JawOpen: .6, BrowInnerUp: .8, ShockL: 1, ShockR: 1 },
  pout: { Mouthpucker: 1, CheeckPuff: 1, ParamMouthForm: -.5 },
};

const bump = (t: number) => Math.sin(Math.PI * t); // 0 -> 1 -> 0 over the gesture
const plateau = (t: number) => Math.min(1, Math.min(t, 1 - t) * 5); // eases in, holds, eases out
const wave = (t: number, n: number) => Math.sin(2 * Math.PI * n * t);

// Position and Lean move the whole figure through physics, so hair and clothes follow.
const GESTURES: Record<string, { seconds: number, at: (t: number) => Record<string, number> }> = {
  nod: { seconds: 1, at: t => { const v = Math.abs(wave(t, 1)) * bump(t); return { LeanInput: v * .7, ParamAngleY: -v, ParamBodyAngleY: -v * .4 }; } },
  shake: { seconds: 1.1, at: t => { const v = wave(t, 2.5) * bump(t); return { PositionX: v * .45, ParamAngleX: v, ParamBodyAngleX: v * .4 }; } },
  tilt: { seconds: 1.6, at: t => { const v = plateau(t); return { PositionX: v * .35, ParamAngleZ: v, ParamBodyAngleZ: v * .6 }; } },
  hop: { seconds: 1, at: t => { const v = Math.abs(wave(t, 1)) * bump(t); return { PositionY: v, ParamBodyAngleY: v * .3 }; } },
  shrink: { seconds: 1.2, at: t => { const v = plateau(t); return { LeanInput: v * .8, PositionY: -v * .5, ParamAngleY: -v }; } },
  sway: { seconds: 1.8, at: t => { const v = wave(t, 1) * bump(t); return { PositionX: v * .6, ParamBodyAngleZ: v, ParamAngleZ: v }; } },
};

class Companion extends CubismUserModel {
  expressions = new Map<string, { name: string, value: number, blend: string }[]>();
  actions: any[] = [];
  motions = new Map<string, any>();
  hotkeyExpressions: string[] = [];
  frozenMotion = '';
  manual = '';
  wanted: string[] = [];
  weights = new Map<string, number>();
  indexes = new Map<string, number>();
  gesture: { name: string, t: number } | null = null;
  asleep = false;
  drowse = 0;
  talking = 0;
  probe: { x: number, y: number } | null = null;
  over = false;
  idle: any;
  blink: CubismEyeBlink;
  baseline: number[];
  elapsed = 0;
  gaze = { x: 0, y: 0 };
  blinkIds = new csmVector<any>();
  lipIds = new csmVector<any>();

  setup(setting: CubismModelSettingJson, data: ArrayBuffer, physics?: ArrayBuffer, pose?: ArrayBuffer) {
    this.loadModel(data, true);
    if (!this._model) throw new Error('无法打开 .moc3，请检查 Cubism 模型版本');
    if (physics) this.loadPhysics(physics, physics.byteLength);
    if (pose) this.loadPose(pose, pose.byteLength);
    this.blink = CubismEyeBlink.create(setting);
    for (let i = 0; i < setting.getEyeBlinkParameterCount(); i++) this.blinkIds.pushBack(setting.getEyeBlinkParameterId(i));
    for (let i = 0; i < setting.getLipSyncParameterCount(); i++) this.lipIds.pushBack(setting.getLipSyncParameterId(i));
    this.baseline = Array.from({ length: this._model.getParameterCount() }, (_, i) => this._model.getParameterValueByIndex(i));
  }

  motion(data: ArrayBuffer, loop: boolean) {
    const motion = this.loadMotion(data, data.byteLength, null);
    if (!motion) throw new Error('动作文件无法读取');
    motion.setLoop(loop);
    motion.setEffectIds(this.blinkIds, this.lipIds);
    return motion;
  }

  // Expression, reaction and gesture layers are added after saveParameters, so they
  // never accumulate, never stop a motion, and can fade independently of each other.
  expression(name: string) {
    this.manual = name;
    if (name) return;
    this.reset();
  }

  index(name: string) {
    let found = this.indexes.get(name);
    if (found === undefined) {
      found = this._model.getParameterIndex(CubismFramework.getIdManager().getId(name));
      if (found >= this.baseline.length) found = -1; // Framework hands out spare slots for unknown ids
      this.indexes.set(name, found);
    }
    return found;
  }

  nudge(name: string, fraction: number) {
    const i = this.index(name);
    if (i < 0 || !fraction) return;
    const from = this.baseline[i];
    const span = fraction > 0 ? this._model.getParameterMaximumValue(i) - from : from - this._model.getParameterMinimumValue(i);
    this._model.addParameterValueByIndex(i, fraction * span);
  }

  layers(dt: number, still: boolean) {
    const wanted = new Set([this.manual, ...this.wanted, ...this.hotkeyExpressions].filter(Boolean));
    wanted.forEach(name => { if (!this.weights.has(name)) this.weights.set(name, 0); });
    this.weights.forEach((weight, name) => {
      const target = wanted.has(name) ? 1 : 0;
      const next = still ? target : target > weight ? Math.min(target, weight + dt / .25) : Math.max(target, weight - dt / .35);
      if (!next && !target) { this.weights.delete(name); return; }
      this.weights.set(name, next);
      const expression = this.expressions.get(name);
      if (expression) {
        for (const part of expression) {
          const i = this.index(part.name);
          if (i < 0) continue;
          if (part.blend === 'Overwrite') this._model.setParameterValueByIndex(i, part.value, next);
          else if (part.blend === 'Multiply') this._model.multiplyParameterValueByIndex(i, part.value, next);
          else this._model.addParameterValueByIndex(i, part.value, next);
        }
      } else {
        const face = FACES[name];
        if (face) for (const id of Object.keys(face)) this.nudge(id, face[id] * next);
      }
    });
  }

  animate(dt: number) {
    if (this.gesture) {
      const gesture = GESTURES[this.gesture.name];
      this.gesture.t += dt / gesture.seconds;
      if (this.gesture.t >= 1) this.gesture = null;
      else {
        const offsets = gesture.at(this.gesture.t);
        for (const id of Object.keys(offsets)) this.nudge(id, offsets[id]);
      }
    }
    if (this.talking > 0) {
      this.talking -= dt;
      this.nudge('ParamMouthOpenY', Math.abs(Math.sin(this.elapsed * 11)) * .5);
    }
    this.drowse += ((this.asleep ? 1 : 0) - this.drowse) * (1 - Math.exp(-dt * 2.5));
    if (this.drowse < .01) return;
    this.nudge('ParamAngleY', -this.drowse * .5);
    this.nudge('ParamAngleZ', this.drowse * .25);
    for (const id of ['ParamEyeLOpen', 'ParamEyeROpen']) {
      const i = this.index(id);
      if (i >= 0) this._model.setParameterValueByIndex(i, this._model.getParameterValueByIndex(i) * (1 - this.drowse));
    }
  }

  reset() {
    this.frozenMotion = '';
    this._motionManager.stopAllMotions();
    this.baseline.forEach((value, i) => this._model.setParameterValueByIndex(i, value));
    this._model.saveParameters();
  }

  action(index: number) {
    if (!this.actions[index]) return;
    this.reset();
    this.actions[index].setLoop(false);
    this._motionManager.startMotionPriority(this.actions[index], false, 3);
  }

  triggerMotion(file: string, freeze: boolean) {
    const motion = this.motions.get(file);
    if (!motion) return;
    if (freeze && this.frozenMotion === file) {
      this.reset();
      return;
    }
    this._motionManager.stopAllMotions();
    this.frozenMotion = freeze ? file : '';
    motion.setLoop(false);
    this._motionManager.startMotionPriority(motion, false, 3);
  }

  changeIdle(file: string) {
    const motion = this.motions.get(file);
    if (!motion) return;
    this._motionManager.stopAllMotions();
    this.frozenMotion = '';
    this.idle = motion;
  }

  update(dt: number, x: number, y: number, still: boolean) {
    this.elapsed += dt;
    this._model.loadParameters();
    if (!still) {
      if (this.idle && !this.frozenMotion && this._motionManager.isFinished()) {
        this.idle.setLoop(true);
        this._motionManager.startMotionPriority(this.idle, false, 1);
      }
      this._motionManager.updateMotion(this._model, dt);
    }
    this._model.saveParameters();
    const blend = 1 - Math.exp(-dt * 7);
    this.gaze.x += (x - this.gaze.x) * blend;
    this.gaze.y += (y - this.gaze.y) * blend;
    const id = (name: string) => CubismFramework.getIdManager().getId(name);
    if (!still) {
      this.blink?.updateParameters(this._model, dt);
      this._model.addParameterValueById(id('ParamAngleX'), this.gaze.x * 15);
      this._model.addParameterValueById(id('ParamAngleY'), this.gaze.y * 10);
      this._model.addParameterValueById(id('ParamBodyAngleX'), this.gaze.x * 3);
      this._model.setParameterValueById(id('ParamEyeBallX'), this.gaze.x * .7);
      this._model.setParameterValueById(id('ParamEyeBallY'), this.gaze.y * .6);
      this._model.setParameterValueById(id('ParamBreath'), (Math.sin(this.elapsed * 1.8) + 1) / 2);
    }
    this.layers(dt, still);
    if (!still) {
      this.animate(dt);
      this._physics?.evaluate(this._model, dt);
    }
    this._pose?.updateParameters(this._model, still ? 0 : dt);
    this._model.update();
  }

  draw(gl: WebGLRenderingContext, width: number, height: number) {
    // Fit visible default geometry, rather than the large empty editor canvas.
    const projection = new CubismMatrix44();
    const model = this._model;
    if (!this.bounds) {
      let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
      for (let i = 0; i < model.getDrawableCount(); i++) {
        if (model.getDrawableOpacity(i) < .01) continue;
        const vertices = model.getDrawableVertices(i);
        for (let j = 0; j < vertices.length; j += 2) {
          minX = Math.min(minX, vertices[j]); maxX = Math.max(maxX, vertices[j]);
          minY = Math.min(minY, vertices[j + 1]); maxY = Math.max(maxY, vertices[j + 1]);
        }
      }
      this.bounds = [minX, minY, maxX, maxY];
    }
    // Stored once so idle animation does not make the framing pulse.
    const [minX, minY, maxX, maxY] = this.bounds;
    if (!Number.isFinite(minX) || maxX <= minX || maxY <= minY) throw new Error('模型没有可显示的图形');
    const scale = Math.min(1.8 / (maxX - minX), 1.86 * height / width / (maxY - minY));
    projection.scale(scale, scale * width / height);
    projection.translate(-(minX + maxX) / 2 * scale, -(minY + maxY) / 2 * scale * width / height);
    gl.viewport(0, 0, width, height);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    const renderer = this.getRenderer();
    renderer.setMvpMatrix(projection);
    renderer.setRenderState(null, [0, 0, width, height]);
    renderer.drawModel();
    if (this.probe) {
      // Same frame as the draw: the buffer is cleared once this task ends.
      const pixel = new Uint8Array(4);
      gl.readPixels(Math.round(this.probe.x * width), Math.round((1 - this.probe.y) * height), 1, 1, gl.RGBA, gl.UNSIGNED_BYTE, pixel);
      this.over = pixel[3] > 40;
      this.probe = null;
    }
  }
  bounds: number[];
}

async function companionTexture(file: Blob, limit: number): Promise<ImageBitmap> {
  // VTS textures are PNG. Read the IHDR dimensions before decoding so
  // 4096/8192 atlases can go directly into a smaller GPU texture.
  const header = new DataView(await file.slice(0, 24).arrayBuffer());
  if (header.byteLength < 24 || header.getUint32(0) !== 0x89504e47 || header.getUint32(12) !== 0x49484452) {
    throw new Error('VTS 模型贴图应为 PNG 文件');
  }
  const width = header.getUint32(16), height = header.getUint32(20);
  if (!width || !height) throw new Error('模型贴图尺寸无效');
  const ratio = Math.min(1, limit / Math.max(width, height));
  return createImageBitmap(file, {
    premultiplyAlpha: 'premultiply', colorSpaceConversion: 'none',
    resizeWidth: Math.max(1, Math.round(width * ratio)),
    resizeHeight: Math.max(1, Math.round(height * ratio)),
    resizeQuality: 'high',
  });
}

export async function createCompanion(canvas: HTMLCanvasElement, archive: { manifest: string, files: Map<string, Blob> }, signal: AbortSignal, progress = (_message: string) => {}) {
  const gl = canvas.getContext('webgl', { alpha: true, premultipliedAlpha: true, antialias: true, powerPreference: 'low-power' });
  if (!gl) throw new Error('当前设备无法显示 Live2D，请开启浏览器的图形加速后重试');
  const model = new Companion();
  const textures: WebGLTexture[] = [];
  let disposed = false;
  const dispose = () => {
    if (disposed) return;
    disposed = true;
    model.release();
    model.motions.forEach(motion => ACubismMotion.delete(motion));
    textures.forEach(t => gl.deleteTexture(t));
    CubismShaderManager_WebGL.deleteInstance();
    if (CubismFramework.isInitialized()) CubismFramework.dispose();
    gl.getExtension('WEBGL_lose_context')?.loseContext();
  };
  const asset = (name: string) => {
    const file = archive.files.get(name);
    if (!file) throw new Error('缺少模型文件：' + name);
    return file;
  };
  const read = async (name: string) => {
    signal.throwIfAborted();
    const bytes = await asset(name).arrayBuffer();
    signal.throwIfAborted();
    return bytes;
  };
  try {
    signal.throwIfAborted();
    progress('正在准备动画…');
    CubismFramework.startUp();
    CubismFramework.initialize(64 * 1024 * 1024);
    const data = new TextEncoder().encode(archive.manifest).buffer;
    const json = JSON.parse(archive.manifest);
    const settings = new CubismModelSettingJson(data, data.byteLength);
    const refs = json.FileReferences;
    progress('正在读取模型…');
    const moc = await read(refs.Moc);
    const physics = refs.Physics ? await read(refs.Physics) : undefined;
    const pose = refs.Pose ? await read(refs.Pose) : undefined;
    signal.throwIfAborted();
    progress('正在初始化模型…');
    model.setup(settings, moc, physics, pose);
    // The default single 256px mask texture holds 36 clip groups; this model has far more.
    // Groups past the limit are drawn unclipped: blush, nose highlight and inner mouth all show.
    model.createRenderer();
    const clipGroups: number = (model.getRenderer() as any)._clippingManager?._clippingContextListForMask.getSize() ?? 0;
    if (clipGroups > 36) model.createRenderer(Math.ceil(clipGroups / 32));
    model.getRenderer().setClippingMaskBufferSize(1024);
    model.getRenderer().startUp(gl);
    model.getRenderer().setIsPremultipliedAlpha(true);
    const textureLimit = Math.min(2048, gl.getParameter(gl.MAX_TEXTURE_SIZE),
      Math.floor(Math.sqrt((128 * 1024 * 1024) / (Math.max(1, refs.Textures.length) * 4))));
    for (let i = 0; i < refs.Textures.length; i++) {
      progress('正在读取贴图 ' + (i + 1) + ' / ' + refs.Textures.length + '…');
      const bitmap = await companionTexture(asset(refs.Textures[i]), textureLimit);
      try {
        signal.throwIfAborted();
        if (Math.max(bitmap.width, bitmap.height) > gl.getParameter(gl.MAX_TEXTURE_SIZE)) throw new Error('当前设备支持的贴图尺寸过小');
        const texture = gl.createTexture();
        if (!texture) throw new Error('贴图显存不足');
        textures.push(texture);
        gl.bindTexture(gl.TEXTURE_2D, texture);
        // ImageBitmap ignores UNPACK_PREMULTIPLY_ALPHA_WEBGL; premultiply at decode.
        gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, bitmap);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
        model.getRenderer().bindTexture(i, texture);
      } finally { bitmap.close(); }
    }
    progress('正在准备表情和动作…');
    for (const expression of refs.Expressions ?? []) {
      const data = await read(expression.File);
      const parts = JSON.parse(new TextDecoder().decode(data)).Parameters ?? [];
      model.expressions.set(expression.Name, parts.filter(p => typeof p?.Id === 'string' && Number.isFinite(p.Value))
        .map(p => ({ name: p.Id, value: p.Value, blend: p.Blend })));
    }
    const actions: string[] = [];
    for (const [group, entries] of Object.entries(refs.Motions ?? {})) {
      if (!Array.isArray(entries)) continue;
      for (const entry of entries) {
        const idle = /^idle$/i.test(group) && !model.idle;
        let motion = model.motions.get(entry.File);
        if (!motion) {
          motion = model.motion(await read(entry.File), idle);
          model.motions.set(entry.File, motion);
        }
        if (idle) model.idle = motion;
        else {
          actions.push(entry.Name || entry.File.split(/[\\/]/).at(-1).replace(/\.motion3\.json$/i, ''));
          model.actions.push(motion);
        }
      }
    }
    // R4 embeds shader sources; no CDN or shader fetch at runtime.
    const shader = CubismShaderManager_WebGL.getInstance().getShader(gl);
    shader.generateShaders();
    progress('正在完成准备…');
    signal.throwIfAborted();
    return {
      expressions: [...model.expressions.keys()],
      actions,
      draw: (dt: number, x: number, y: number, still: boolean) => {
        if (disposed) return;
        model.update(dt, x, y, still);
        model.draw(gl, canvas.width, canvas.height);
      },
      expression: (name: string) => model.expression(name),
      action: (index: number) => model.action(index),
      setHotkeyExpressions: (names: string[]) => { model.hotkeyExpressions = names; },
      clearExpressions: () => { model.manual = ''; model.hotkeyExpressions = []; },
      triggerMotion: (file: string, freeze: boolean) => model.triggerMotion(file, freeze),
      changeIdle: (file: string) => model.changeIdle(file),
      mood: (names: string[]) => { model.wanted = names; },
      gesture: (name: string) => { if (GESTURES[name]) model.gesture = { name, t: 0 }; },
      talk: (seconds: number) => { model.talking = seconds; },
      sleep: (value: boolean) => { model.asleep = value; },
      probe: (x: number, y: number) => { model.probe = { x, y }; },
      over: () => model.over,
      dispose,
    };
  } catch (error) { dispose(); throw error; }
}
