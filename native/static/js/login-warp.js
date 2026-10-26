'use strict';

// 登录页的星空与曲率跃迁（login.go 的登录页引用，登录前就能读到，所以不放在要登录的 js/ 路由下取）。
// 空闲：多层星点慢慢漂、淡淡的星云、右上方一个慢慢旋转的螺旋星系，鼠标移动时视角轻微偏移。
// 画面中间是待机的飞船（双刃曲率战列舰，光线步进），登录框半透明叠在上面。
// 登录成功后 warpDrive.launch()，约 6 秒：
//   充能 0–1.4s（曲率环逐格点亮、引擎变亮、画面微震）→ 跃迁 1.4–3.8s（镜头跟在船后，星光拉成长线、蓝白隧道）
//   → 出跃迁 3.8–4.6s（闪一下、前方出现带光环的蓝紫星球）→ 飞船冲向星球 4.6–6s → 白光进入素材库。
// 点一下或按任意键跳过。WebGL 画星云 / 星系 / 隧道 / 星球；不支持时退回 Canvas 2D 简化版。
// 系统开了「减少动态效果」：只画一帧静止的星空，不播放跃迁。音效用 Web Audio 现场合成，默认关。

(function () {
  const canvas = document.getElementById('space');
  if (!canvas) return;
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
  const N = 900;
  const stars = [];
  for (let i = 0; i < N; i++) stars.push(spawn({}, Math.random()));
  function spawn(s, z) {
    s.x = (Math.random() * 2 - 1) * 1.6;
    s.y = (Math.random() * 2 - 1) * 1.6;
    s.z = z;
    s.b = 0.35 + Math.random() * 0.65;
    s.w = 0.7 + Math.random() * 0.9;
    const tint = Math.random();
    s.c = tint < 0.6 ? [1, 1, 1] : tint < 0.85 ? [0.7, 0.82, 1] : [1, 0.86, 0.7];
    return s;
  }

  // ---------- 时间轴 ----------
  const T = { charge: 1.4, warp: 3.8, exit: 4.6, end: 6.0 };
  const flight = { on: false, t0: 0, done: null, left: false };
  const look = { x: 0, y: 0, tx: 0, ty: 0 };
  const perf = { sum: 0, n: 0, scale: 1 }; // 帧时间统计；太卡时降分辨率
  const smooth = (a, b, x) => { const t = Math.min(1, Math.max(0, (x - a) / (b - a))); return t * t * (3 - 2 * t); };

  // state(t)：这一刻的速度、焦距、隧道强度、星系可见度、震动、闪光、星球大小与透明度
  function state(t) {
    if (!flight.on) return { v: 0.03, f: 1, warp: 0, galaxy: 1, shake: 0, flash: 0, planet: 0, pa: 0, white: 0, trail: 0.06, charge: 0 };
    const charge = smooth(0, T.charge, t), go = smooth(T.charge, T.charge + 1.1, t), out = smooth(T.warp, T.exit, t);
    let v = 0.03 - 0.028 * charge + 7 * go * go * (1 - out) + 0.35 * out * (1 - smooth(T.exit, T.exit + 0.6, t)) + 0.06 * smooth(T.exit, T.end, t);
    const planetT = Math.max(0, t - T.warp - 0.1);
    return {
      v,
      f: 1 - 0.18 * charge * (1 - go) + 0.12 * go * (1 - out),
      warp: smooth(T.charge, T.charge + 0.5, t) * (1 - smooth(T.warp - 0.1, T.warp + 0.4, t)),
      galaxy: 1 - smooth(T.charge - 0.3, T.charge + 0.4, t),
      shake: 3.2 * charge * (1 - go) + 2.2 * go * (1 - out) + 1.5 * (1 - smooth(T.warp, T.warp + 0.5, t)) * out,
      flash: Math.max(0, 1 - Math.abs(t - T.warp) / 0.22) * 0.75,
      planet: 0.025 * Math.exp(planetT * 2.65),
      pa: smooth(T.warp, T.warp + 0.5, t),
      white: smooth(T.end - 0.55, T.end, t),
      trail: 0.06 + 0.1 * go,
      charge: charge * (1 - smooth(T.charge, T.charge + 0.3, t)), // 中心的能量光团和收缩的光环
    };
  }

  // ---------- 星星：更新位置，算出每颗星的头、尾（屏幕像素，原点在中心、y 向上） ----------
  let W = 0, H = 0, DPR = 1, S = 1;
  function resize() {
    DPR = Math.min(window.devicePixelRatio || 1, 1.5) * perf.scale;
    W = Math.floor(innerWidth * DPR);
    H = Math.floor(innerHeight * DPR);
    canvas.width = W;
    canvas.height = H;
    S = Math.min(W, H) * 0.5;
  }
  function stepStars(dt, st, time) {
    const out = [];
    const rot = time * 0.004, cs = Math.cos(rot), sn = Math.sin(rot);
    const lx = look.x * 18 * DPR, ly = -look.y * 18 * DPR;
    for (const s of stars) {
      s.z -= st.v * dt;
      if (s.z <= 0.02) spawn(s, 1 + Math.random() * 0.2);
      const x = s.x * cs - s.y * sn, y = s.x * sn + s.y * cs;
      const k = S * st.f;
      const hz = s.z, tz = Math.min(1.25, s.z + st.v * st.trail + 0.004);
      const hx = x / hz * k + lx * (1 - hz), hy = y / hz * k + ly * (1 - hz);
      const tx = x / tz * k + lx * (1 - tz), ty = y / tz * k + ly * (1 - tz);
      if (Math.abs(hx) > W && Math.abs(tx) > W) continue;
      const fade = Math.min(1, (1.2 - s.z) * 3);
      const bright = s.b * fade * (0.35 + 0.65 * (1 - s.z)) * (1 + st.warp * 0.6);
      const width = (0.9 + 2.2 * (1 - s.z)) * s.w * DPR;
      const c = st.warp > 0.05 ? [s.c[0] * 0.75 + 0.1, s.c[1] * 0.85 + 0.1, 1] : s.c;
      out.push({ hx, hy, tx, ty, width, r: c[0] * bright, g: c[1] * bright, b: c[2] * bright });
    }
    return out;
  }

  // ---------- WebGL ----------
  const GLSL_NOISE = 'float hash(vec2 p){return fract(sin(dot(p,vec2(127.1,311.7)))*43758.5453);}' +
    'float noise(vec2 p){vec2 i=floor(p),f=fract(p);f=f*f*(3.-2.*f);return mix(mix(hash(i),hash(i+vec2(1.,0.)),f.x),mix(hash(i+vec2(0.,1.)),hash(i+vec2(1.,1.)),f.x),f.y);}' +
    'float fbm(vec2 p){float v=0.,a=.5;for(int i=0;i<5;i++){v+=a*noise(p);p=p*2.03+vec2(1.7,9.2);a*=.5;}return v;}';
  const QUAD_VS = 'attribute vec2 aP;void main(){gl_Position=vec4(aP,0.,1.);}';
  // 背景：深空渐变、星云、右上方的螺旋星系、跃迁时的放射状隧道
  const BG_FS = 'precision mediump float;uniform vec2 uRes,uLook;uniform float uTime,uWarp,uGalaxy,uCharge;' + GLSL_NOISE +
    'void main(){vec2 uv=(gl_FragCoord.xy-.5*uRes)/min(uRes.x,uRes.y);vec2 p=uv+uLook*.03;' +
    'vec3 col=mix(vec3(.010,.014,.035),vec3(.028,.018,.065),smoothstep(-.9,.9,p.y));' +
    'float n=fbm(p*1.5+vec2(uTime*.008,0.));float m=fbm(p*3.+vec2(0.,-uTime*.006)+n);' +
    'col+=vec3(.22,.10,.45)*pow(n,3.)*.9+vec3(.04,.20,.40)*pow(m,4.)*.9;' +
    'vec2 g=p-(.5*uRes/min(uRes.x,uRes.y)-vec2(.14,.2));float ca=cos(.5),sa=sin(.5);g=vec2(g.x*ca-g.y*sa,g.x*sa+g.y*ca);g.y/=.42;' +
    'float r=length(g),a=atan(g.y,g.x);' +
    'float arms=pow(.5+.5*cos(2.*a-log(r+.002)*4.5+uTime*.06),3.);' +
    'float disc=exp(-r*6.5)*(.25+arms*1.3)*smoothstep(0.,.05,r)+exp(-r*34.)*1.8;' +
    'float dust=.55+.45*fbm(g*10.+vec2(a*2.,0.));' +
    'col+=uGalaxy*disc*dust*vec3(.78,.72,1.)*.6;' +
    'if(uWarp>0.){float rr=length(uv),aa=atan(uv.y,uv.x);' +
    'float s1=pow(noise(vec2(aa*26.,rr*1.5-uTime*7.)),7.);float s2=pow(noise(vec2(aa*61.+3.,rr*2.5-uTime*11.)),9.);' +
    'float tun=(s1*1.4+s2)*smoothstep(.04,.8,rr)+exp(-rr*4.)*.55;' +
    'col+=uWarp*tun*vec3(.45,.68,1.);col=mix(col,col*vec3(.8,.92,1.3),uWarp*.6);}' +
    'if(uCharge>0.){float rc=length(uv);float ring=exp(-abs(rc-.2*(1.-.45*uCharge))*60.)*(.6+.4*sin(uTime*30.));' +
    'col+=uCharge*(exp(-rc*7.)*.9+ring*.7)*vec3(.45,.7,1.);}' +
    'col*=1.-.38*dot(uv,uv);gl_FragColor=vec4(col,1.);}';
  // 星星：每颗星一条带宽度的光线（静止时就是一个小点），头亮尾暗，加法混合
  const STAR_VS = 'attribute vec2 aPos;attribute vec2 aUV;attribute vec3 aCol;uniform vec2 uRes;varying vec2 vUV;varying vec3 vCol;' +
    'void main(){vUV=aUV;vCol=aCol;gl_Position=vec4(aPos/(uRes*.5),0.,1.);}';
  const STAR_FS = 'precision mediump float;varying vec2 vUV;varying vec3 vCol;' +
    'void main(){float c=1.-vUV.y*vUV.y;float a=c*c*mix(.08,1.,vUV.x*vUV.x);gl_FragColor=vec4(vCol*a,1.);}';
  // 星球：带条纹的蓝紫气态星球、左上来的光、边缘大气辉光、倾斜的光环（后半圈被星球挡住）
  const PLANET_FS = 'precision mediump float;uniform vec2 uC;uniform float uR,uT,uA;' + GLSL_NOISE +
    'void main(){vec2 p=(gl_FragCoord.xy-uC)/uR;float d=length(p);vec3 col=vec3(0.);float al=0.;' +
    'float ca=cos(.38),sa=sin(.38);vec2 q=vec2(p.x*ca+p.y*sa,-p.x*sa+p.y*ca);float re=length(vec2(q.x,q.y/.2));' +
    'float ring=smoothstep(1.32,1.38,re)*(1.-smoothstep(2.1,2.18,re))*(.5+.5*sin(re*38.)*sin(re*11.+1.));' +
    'if(d<1.){float z=sqrt(1.-d*d);vec3 nn=vec3(p,z);float lat=asin(clamp(nn.y,-1.,1.));float lon=atan(nn.x,nn.z)+uT*.04;' +
    'float b=fbm(vec2(lon*1.4,lat*8.)+vec2(uT*.02,0.));vec3 base=mix(vec3(.18,.2,.58),vec3(.56,.34,.86),b);' +
    'base=mix(base,vec3(.36,.72,.98),smoothstep(.62,.9,fbm(vec2(lon*3.,lat*22.))));' +
    'float lit=clamp(dot(nn,normalize(vec3(-.55,.45,.7))),0.,1.);col=base*(.06+1.15*lit)+vec3(.4,.6,1.)*pow(1.-z,3.)*.9;al=1.;' +
    'if(q.y>0.&&ring>0.)ring=0.;}' +
    'float glow=d>1.?exp(-(d-1.)*6.)*.65:0.;col+=vec3(.35,.5,1.)*glow;al=max(al,glow);' +
    'vec3 rc=mix(vec3(.78,.72,.98),vec3(.48,.6,.95),.5+.5*sin(re*6.));col=mix(col,rc,ring*.85);al=max(al,ring*.85);' +
    'gl_FragColor=vec4(col*uA,al*uA);}';

  // 飞船：简化的「双刃曲率战列舰」，光线步进画（需要 highp）。船头朝 +z（画面深处），镜头在船后上方
  const SHIP_FS = [
    'precision highp float;',
    'uniform vec2 uRes;',
    'uniform vec3 uCam, uShip;',
    'uniform vec3 uFwd;',
    'uniform float uRoll, uFocal, uCharge, uEngine, uRing, uWarp, uT, uAlpha;',
    'float sdBox(vec3 p, vec3 b) { vec3 q = abs(p) - b; return length(max(q, 0.)) + min(max(q.x, max(q.y, q.z)), 0.); }',
    'float sdRBox(vec3 p, vec3 b, float r) { return sdBox(p, b - r) - r; }',
    'float sdCylZ(vec3 p, float h, float r) { vec2 d = abs(vec2(length(p.xy), p.z)) - vec2(r, h); return min(max(d.x, d.y), 0.) + length(max(d, 0.)); }',
    'float sdRing(vec3 p, float R, vec2 s) { vec2 d = abs(vec2(length(p.xy) - R, p.z)) - s; return length(max(d, 0.)) + min(max(d.x, d.y), 0.); }',
    'vec2 opU(vec2 a, vec2 b) { return a.x < b.x ? a : b; }',
    '// map：返回（距离, 材质）。1 船体 2 曲率环 3 发动机 4 发光芯 5 航行灯',
    'vec2 map(vec3 p) {',
    '  p -= uShip;',
    '  float c = cos(uRoll), s = sin(uRoll);',
    '  p.xy = mat2(c, -s, s, c) * p.xy;',
    '  // 船体：前窄后宽，上面一层甲板和低矮舰桥',
    '  float tp = 1. - .3 * clamp(p.z / 2., 0., 1.);',
    '  vec3 q = p; q.x /= tp;',
    '  float hull = sdRBox(q - vec3(0., 0., -.4), vec3(.62, .25, 2.), .07) * tp;',
    '  hull = min(hull, sdRBox(p - vec3(0., .25, -.9), vec3(.4, .09, 1.15), .04));',
    '  hull = min(hull, sdRBox(p - vec3(0., .38, -1.3), vec3(.2, .07, .3), .04));',
    '  hull = min(hull, sdRBox(vec3(abs(p.x) - .66, p.y, p.z + .6), vec3(.08, .12, 1.3), .03));',
    '  // 双刃舰艏：左右两片收尖的刃，中间夹一条发光的加速器芯',
    '  vec3 b = vec3(abs(p.x) - .3, p.y, p.z);',
    '  float k = clamp((b.z - 1.3) / 2.8, 0., 1.);',
    '  float bw = mix(.19, .02, k), bh = mix(.2, .035, k);',
    '  float blade = sdBox(vec3(b.x * .19 / bw, b.y * .2 / bh, b.z - 2.7), vec3(.19, .2, 1.4)) * min(bw / .19, bh / .2);',
    '  hull = min(hull, blade);',
    '  vec2 res = vec2(hull, 1.);',
    '  res = opU(res, vec2(sdCylZ(p - vec3(0., 0., 2.3), 1.1, .035), 4.));',
    '  // 两道曲率环和支撑',
    '  res = opU(res, vec2(min(sdRing(p - vec3(0., 0., .25), 1.72, vec2(.045, .075)), sdRing(p - vec3(0., 0., -1.65), 1.72, vec2(.045, .075))), 2.));',
    '  float a = atan(p.y, p.x) + .785398, sec = 1.570796;',
    '  a = mod(a + sec * .5, sec) - sec * .5;',
    '  vec3 sp = vec3(length(p.xy) * cos(a), length(p.xy) * sin(a), p.z);',
    '  float strut = min(sdBox(sp - vec3(1.15, 0., .25), vec3(.55, .028, .028)), sdBox(sp - vec3(1.15, 0., -1.65), vec3(.55, .028, .028)));',
    '  res = opU(res, vec2(strut, 1.));',
    '  // 六台发动机：两排各三台，中间一列稍微靠后',
    '  vec3 e = p - vec3(0., 0., -2.6); e.y = abs(e.y) - .13;',
    '  float eng = min(sdCylZ(e - vec3(0., 0., -.06), .3, .11), sdCylZ(vec3(abs(e.x) - .33, e.y, e.z), .3, .11));',
    '  res = opU(res, vec2(eng, 3.));',
    '  // 刃尖的航行灯',
    '  res = opU(res, vec2(length(vec3(abs(p.x) - .3, p.y - .03, p.z - 4.05)) - .04, 5.));',
    '  return res;',
    '}',
    'vec3 normalAt(vec3 p) {',
    '  vec2 e = vec2(.002, -.002);',
    '  return normalize(e.xyy * map(p + e.xyy).x + e.yyx * map(p + e.yyx).x + e.yxy * map(p + e.yxy).x + e.xxx * map(p + e.xxx).x);',
    '}',
    'void main() {',
    '  vec2 uv = (gl_FragCoord.xy - .5 * uRes) / (.5 * min(uRes.x, uRes.y));',
    '  vec3 fw = normalize(uFwd);',
    '  vec3 rt = normalize(cross(vec3(0., 1., 0.), fw)), up = cross(fw, rt);',
    '  vec3 ro = uCam, rd = normalize(uv.x * rt + uv.y * up + uFocal * fw);',
    '  // 包围球：射线碰不到就直接透明',
    '  vec3 oc = ro - (uShip + vec3(0., 0., .6));',
    '  float bb = dot(oc, rd), cc = dot(oc, oc) - 21.;',
    '  if (bb * bb - cc < 0.) { gl_FragColor = vec4(0.); return; }',
    '  float t = max(0., -bb - sqrt(max(bb * bb - cc, 0.))), m = 0.;',
    '  bool hit = false;',
    '  float glow = 1e3;',
    '  for (int i = 0; i < 90; i++) {',
    '    vec3 p = ro + rd * t;',
    '    vec2 h = map(p);',
    '    // 发动机尾焰：记下射线离喷口后方最近的距离',
    '    vec3 ep = p - uShip - vec3(0., 0., -3.05);',
    '    glow = min(glow, length(vec3(ep.x * .8, ep.y * 1.6, ep.z > 0. ? ep.z * 4. : ep.z * .35)));',
    '    if (h.x < .0015 * t) { hit = true; m = h.y; break; }',
    '    t += h.x * .8;',
    '    if (t > 40.) break;',
    '  }',
    '  vec3 col = vec3(0.);',
    '  float alpha = 0.;',
    '  if (hit) {',
    '    vec3 p = ro + rd * t, n = normalAt(p), lp = p - uShip;',
    '    vec3 L = normalize(vec3(-.45, .8, -.3)), H = normalize(L - rd);',
    '    float dif = max(dot(n, L), 0.), spe = pow(max(dot(n, H), 0.), 40.), fre = pow(1. - max(dot(n, -rd), 0.), 4.);',
    '    float ao = clamp(map(p + n * .12).x / .12, .25, 1.);',
    '    vec3 base = vec3(.44, .47, .53);',
    '    // 装甲板缝和细小的窗灯',
    '    float seam = max(step(.965, fract(lp.z * 2.5)), step(.975, fract(lp.x * 5. + .5)));',
    '    base *= 1. - .4 * seam;',
    '    col = base * (.07 + .95 * dif) * ao + vec3(1.) * spe * .55 + vec3(.3, .45, 1.) * fre * (.35 + uWarp * .8);',
    '    col += vec3(.25, .4, .9) * pow(max(dot(n, vec3(0., 0., 1.)), 0.), 3.) * .25 + vec3(.05, .07, .13) * (n.y * .5 + .5) * ao;',
    '    float edge = smoothstep(.02, 0., abs(lp.y - .34)) * step(abs(lp.x), .4) * step(lp.z, .2) * step(-2., lp.z);',
    '    col += vec3(.3, .6, 1.) * edge * (.4 + uCharge);',
    '    if (m == 2.) {',
    '      // 曲率环：32 格，充能时前环从上往两边、后环从下往两边逐格点亮',
    '      float ang = atan(lp.y, lp.x);',
    '      float cell = fract(ang / 6.283185 * 32. + uRing);',
    '      float gap = step(.1, cell) * step(cell, .9);',
    '      float front = step(-.7, lp.z);',
    '      float fromA = front > .5 ? abs(mod(ang - 1.5708 + 3.1416, 6.2832) - 3.1416) / 3.1416 : abs(mod(ang + 1.5708 + 3.1416, 6.2832) - 3.1416) / 3.1416;',
    '      float fill = clamp(uCharge * 1.15 - (front > .5 ? 0. : .12), 0., 1.);',
    '      float lit = step(fromA, fill);',
    '      col = col * .75 + vec3(.35, .65, 1.) * gap * (.05 + 1.6 * lit + .5 * uWarp) * smoothstep(-.2, .6, dot(n, -rd));',
    '    } else if (m == 3.) {',
    '      float nozzle = smoothstep(-2.85, -2.92, lp.z);',
    '      col = mix(col, vec3(.5, .72, 1.) * (.5 + 1.8 * uEngine), nozzle * smoothstep(.085, .035, length(vec2(abs(lp.x) < .17 ? lp.x : abs(lp.x) - .33, abs(lp.y) - .13))));',
    '    } else if (m == 4.) {',
    '      col = vec3(.35, .65, 1.) * (1.2 + 2.5 * uCharge + 1.5 * uWarp);',
    '    } else if (m == 5.) {',
    '      float blink = step(.82, fract(uT * .7 + (lp.x > 0. ? .5 : 0.)));',
    '      col = (lp.x > 0. ? vec3(.3, 1., .5) : vec3(1., .3, .3)) * (.4 + 2.5 * blink);',
    '    }',
    '    alpha = 1.;',
    '  }',
    '  // 尾焰辉光（叠在船后面）',
    '  float plume = exp(-glow * 4.2) * (.12 + .75 * uEngine);',
    '  col += vec3(.45, .65, 1.) * plume;',
    '  alpha = max(alpha, clamp(plume, 0., 1.));',
    '  gl_FragColor = vec4(col * uAlpha, alpha * uAlpha);',
    '}',
  ].join('\n');

  let gl = null, prog = {}, buf = {}, software = false;
  function compile(vs, fs) {
    const p = gl.createProgram();
    for (const [type, src] of [[gl.VERTEX_SHADER, vs], [gl.FRAGMENT_SHADER, fs]]) {
      const sh = gl.createShader(type);
      gl.shaderSource(sh, src);
      gl.compileShader(sh);
      if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(sh));
      gl.attachShader(p, sh);
    }
    gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p));
    return p;
  }
  function initGL() {
    try {
      gl = canvas.getContext('webgl', { antialias: false, alpha: false, premultipliedAlpha: true });
      if (!gl) return false;
      prog.bg = compile(QUAD_VS, BG_FS);
      prog.star = compile(STAR_VS, STAR_FS);
      prog.planet = compile(QUAD_VS, PLANET_FS);
      // 飞船要逐像素光线步进：没有显卡、用软件渲染（SwiftShader、llvmpipe 等）时太卡，只显示星空；不支持 highp 也不画
      const dbg = gl.getExtension('WEBGL_debug_renderer_info');
      software = /swiftshader|llvmpipe|softpipe|software|basic render/i.test(dbg ? String(gl.getParameter(dbg.UNMASKED_RENDERER_WEBGL)) : '');
      const hp = gl.getShaderPrecisionFormat(gl.FRAGMENT_SHADER, gl.HIGH_FLOAT);
      if (!software && hp && hp.precision > 0) try { prog.ship = compile(QUAD_VS, SHIP_FS); } catch (e) { prog.ship = null; }
      buf.quad = gl.createBuffer();
      gl.bindBuffer(gl.ARRAY_BUFFER, buf.quad);
      gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, -1, 1, 1, -1, 1, 1]), gl.STATIC_DRAW);
      buf.star = gl.createBuffer();
      buf.data = new Float32Array(N * 6 * 7);
      return true;
    } catch (e) {
      gl = null;
      return false;
    }
  }
  function u(p, name) { return gl.getUniformLocation(p, name); }
  function drawQuad(p) {
    gl.bindBuffer(gl.ARRAY_BUFFER, buf.quad);
    const a = gl.getAttribLocation(p, 'aP');
    gl.enableVertexAttribArray(a);
    gl.vertexAttribPointer(a, 2, gl.FLOAT, false, 0, 0);
    gl.drawArrays(gl.TRIANGLES, 0, 6);
    gl.disableVertexAttribArray(a);
  }
  function renderGL(time, st, list) {
    gl.viewport(0, 0, W, H);
    gl.disable(gl.BLEND);
    gl.useProgram(prog.bg);
    gl.uniform2f(u(prog.bg, 'uRes'), W, H);
    gl.uniform2f(u(prog.bg, 'uLook'), look.x, look.y);
    gl.uniform1f(u(prog.bg, 'uTime'), time);
    gl.uniform1f(u(prog.bg, 'uWarp'), st.warp);
    gl.uniform1f(u(prog.bg, 'uGalaxy'), st.galaxy);
    gl.uniform1f(u(prog.bg, 'uCharge'), st.charge);
    drawQuad(prog.bg);
    // 星星
    const d = buf.data;
    let n = 0;
    for (const s of list) {
      let dx = s.hx - s.tx, dy = s.hy - s.ty, len = Math.hypot(dx, dy);
      let tx = s.tx, ty = s.ty;
      if (len < s.width) { const k = len ? s.width / len : 0; tx = s.hx - (len ? dx * k : s.width); ty = s.hy - (len ? dy * k : 0); dx = s.hx - tx; dy = s.hy - ty; len = Math.hypot(dx, dy); }
      const nx = -dy / len * s.width * 0.5, ny = dx / len * s.width * 0.5;
      const v = [[tx - nx, ty - ny, 0, -1], [tx + nx, ty + ny, 0, 1], [s.hx + nx, s.hy + ny, 1, 1], [tx - nx, ty - ny, 0, -1], [s.hx + nx, s.hy + ny, 1, 1], [s.hx - nx, s.hy - ny, 1, -1]];
      for (const p of v) { d[n++] = p[0]; d[n++] = p[1]; d[n++] = p[2]; d[n++] = p[3]; d[n++] = s.r; d[n++] = s.g; d[n++] = s.b; }
    }
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE);
    gl.useProgram(prog.star);
    gl.uniform2f(u(prog.star, 'uRes'), W, H);
    gl.bindBuffer(gl.ARRAY_BUFFER, buf.star);
    gl.bufferData(gl.ARRAY_BUFFER, d.subarray(0, n), gl.DYNAMIC_DRAW);
    const loc = ['aPos', 'aUV', 'aCol'].map((x) => gl.getAttribLocation(prog.star, x));
    gl.enableVertexAttribArray(loc[0]); gl.vertexAttribPointer(loc[0], 2, gl.FLOAT, false, 28, 0);
    gl.enableVertexAttribArray(loc[1]); gl.vertexAttribPointer(loc[1], 2, gl.FLOAT, false, 28, 8);
    gl.enableVertexAttribArray(loc[2]); gl.vertexAttribPointer(loc[2], 3, gl.FLOAT, false, 28, 16);
    gl.drawArrays(gl.TRIANGLES, 0, n / 7);
    loc.forEach((l) => gl.disableVertexAttribArray(l));
    // 星球
    if (st.pa > 0) {
      gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
      gl.useProgram(prog.planet);
      gl.uniform2f(u(prog.planet, 'uC'), W * 0.5, H * 0.5);
      gl.uniform1f(u(prog.planet, 'uR'), st.planet * Math.min(W, H));
      gl.uniform1f(u(prog.planet, 'uT'), time);
      gl.uniform1f(u(prog.planet, 'uA'), st.pa);
      drawQuad(prog.planet);
    }
    if (prog.ship) renderShip(time, st);
  }

  // ---------- 飞船的姿态与镜头 ----------
  const ship = { spin: 0, t: 0 };
  function shipView(time, st, t, dt) {
    const on = flight.on;
    const charge = on ? smooth(0, T.charge * 0.9, t) : 0, go = on ? smooth(T.charge, T.charge + 0.8, t) : 0;
    const arrive = on ? Math.max(0, (t - T.exit + 0.3) / (T.end - T.exit + 0.3)) : 0;
    ship.spin += dt * (0.02 + 0.5 * charge + 1.6 * go * (1 - arrive));
    const jit = go * (1 - arrive) * 0.018;
    // 待机：斜后上方的四分之三视角（看得到整条船和双刃舰艏）；充能时镜头转到正后方，跃迁时跟在船后
    const k = on ? smooth(0.15, T.charge + 0.5, t) : 0;
    const mix3 = (a, b) => a.map((x, i) => x + (b[i] - x) * k);
    const cam = mix3([3.3 + look.x * 0.5, 2.5 - look.y * 0.3, -6.6], [0, 1.3, -7.4 + 0.4 * charge * (1 - go)]);
    const target = mix3([0, -0.05, 0.9], [0, 0.55, 6]);
    const fwd = [target[0] - cam[0], target[1] - cam[1], target[2] - cam[2]];
    return {
      cam,
      fwd,
      ship: [jit * Math.sin(time * 87), 0.05 * Math.sin(time * 1.1) + jit * Math.cos(time * 71), 34 * arrive * arrive],
      roll: 0.025 * Math.sin(time * 0.7),
      focal: 1.75 - 0.25 * st.warp,
      engine: on ? 0.4 + 0.6 * charge + 0.8 * go * (1 - arrive) + 0.4 * arrive : 0.3 + 0.08 * Math.sin(time * 2.3),
      charge,
    };
  }
  function renderShip(time, st) {
    const v = shipView(time, st, flight.on ? (performance.now() - flight.t0) / 1000 : 0, frameDt);
    // 只在飞船所在的方块里画（包围球投到屏幕上），省得整屏光线步进
    const d = [v.ship[0] - v.cam[0], v.ship[1] - v.cam[1], v.ship[2] - v.cam[2]];
    const fl = Math.hypot(v.fwd[0], v.fwd[1], v.fwd[2]), fw = v.fwd.map((x) => x / fl);
    let rt = [fw[2], 0, -fw[0]];
    const rl = Math.hypot(rt[0], rt[2]) || 1;
    rt = rt.map((x) => x / rl);
    const up = [fw[1] * rt[2] - fw[2] * rt[1], fw[2] * rt[0] - fw[0] * rt[2], fw[0] * rt[1] - fw[1] * rt[0]];
    const dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
    const depth = dot(d, fw), half = 0.5 * Math.min(W, H);
    gl.enable(gl.SCISSOR_TEST);
    if (depth > 2) {
      const r = 5.4 / depth * v.focal * half * 1.3;
      const cx = dot(d, rt) / depth * v.focal * half + W / 2, cy = dot(d, up) / depth * v.focal * half + H / 2;
      const x0 = Math.max(0, Math.floor(cx - r)), y0 = Math.max(0, Math.floor(cy - r));
      gl.scissor(x0, y0, Math.min(W, Math.ceil(cx + r)) - x0, Math.min(H, Math.ceil(cy + r)) - y0);
    } else gl.scissor(0, 0, W, H);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    gl.useProgram(prog.ship);
    const p = prog.ship;
    gl.uniform2f(u(p, 'uRes'), W, H);
    gl.uniform3f(u(p, 'uCam'), v.cam[0], v.cam[1], v.cam[2]);
    gl.uniform3f(u(p, 'uShip'), v.ship[0], v.ship[1], v.ship[2]);
    gl.uniform3f(u(p, 'uFwd'), v.fwd[0], v.fwd[1], v.fwd[2]);
    gl.uniform1f(u(p, 'uRoll'), v.roll);
    gl.uniform1f(u(p, 'uFocal'), v.focal);
    gl.uniform1f(u(p, 'uCharge'), v.charge);
    gl.uniform1f(u(p, 'uEngine'), v.engine);
    gl.uniform1f(u(p, 'uRing'), ship.spin);
    gl.uniform1f(u(p, 'uWarp'), st.warp);
    gl.uniform1f(u(p, 'uT'), time);
    gl.uniform1f(u(p, 'uAlpha'), 1);
    drawQuad(p);
    gl.disable(gl.SCISSOR_TEST);
  }

  // ---------- Canvas 2D 简化版 ----------
  let ctx = null;
  function render2D(time, st, list) {
    const g = ctx.createLinearGradient(0, 0, 0, H);
    g.addColorStop(0, '#07051a');
    g.addColorStop(1, '#02030a');
    ctx.globalCompositeOperation = 'source-over';
    ctx.fillStyle = g;
    ctx.fillRect(0, 0, W, H);
    ctx.globalCompositeOperation = 'lighter';
    ctx.lineCap = 'round';
    for (const s of list) {
      ctx.strokeStyle = 'rgba(' + Math.round(s.r * 255) + ',' + Math.round(s.g * 255) + ',' + Math.round(s.b * 255) + ',1)';
      ctx.lineWidth = s.width;
      ctx.beginPath();
      ctx.moveTo(W / 2 + s.tx, H / 2 - s.ty);
      ctx.lineTo(W / 2 + s.hx + 0.1, H / 2 - s.hy);
      ctx.stroke();
    }
    if (st.pa > 0) {
      const R = st.planet * Math.min(W, H), cx = W * 0.5, cy = H * 0.47;
      ctx.globalCompositeOperation = 'source-over';
      ctx.globalAlpha = st.pa;
      const p = ctx.createRadialGradient(cx - R * 0.4, cy - R * 0.4, R * 0.1, cx, cy, R);
      p.addColorStop(0, '#8f7bf0');
      p.addColorStop(0.7, '#3a3a9e');
      p.addColorStop(1, '#141640');
      ctx.fillStyle = p;
      ctx.beginPath();
      ctx.arc(cx, cy, R, 0, Math.PI * 2);
      ctx.fill();
      ctx.strokeStyle = 'rgba(190,180,250,.7)';
      ctx.lineWidth = Math.max(1, R * 0.12);
      ctx.beginPath();
      ctx.ellipse(cx, cy, R * 1.75, R * 0.36, -0.38, 0, Math.PI);
      ctx.stroke();
      ctx.globalAlpha = 1;
    }
  }

  // ---------- 音效（Web Audio 现场合成；默认关，右上角开关记在本机） ----------
  let ac = null;
  const soundOn = () => { try { return localStorage.getItem('vrclib.loginSound') === '1'; } catch (e) { return false; } };
  function audio() {
    if (!soundOn()) return null;
    try { ac = ac || new (window.AudioContext || window.webkitAudioContext)(); } catch (e) { return null; }
    if (ac.state === 'suspended') ac.resume();
    return ac;
  }
  function noiseBuffer(a, secs) {
    const b = a.createBuffer(1, a.sampleRate * secs, a.sampleRate), d = b.getChannelData(0);
    for (let i = 0; i < d.length; i++) d[i] = Math.random() * 2 - 1;
    return b;
  }
  function env(g, t, pts) { g.gain.setValueAtTime(0.0001, t); for (const [dt, v] of pts) g.gain.exponentialRampToValueAtTime(Math.max(0.0001, v), t + dt); }
  function playWarp() {
    const a = audio();
    if (!a) return;
    const t = a.currentTime, out = a.createGain();
    out.gain.value = 0.9;
    out.connect(a.destination);
    // 充能：低沉锯齿声慢慢升高、滤波器打开
    const o = a.createOscillator(), f = a.createBiquadFilter(), g = a.createGain();
    o.type = 'sawtooth';
    o.frequency.setValueAtTime(36, t);
    o.frequency.exponentialRampToValueAtTime(130, t + T.charge);
    o.frequency.exponentialRampToValueAtTime(60, t + T.exit);
    f.type = 'lowpass';
    f.frequency.setValueAtTime(180, t);
    f.frequency.exponentialRampToValueAtTime(2600, t + T.charge);
    f.frequency.exponentialRampToValueAtTime(260, t + T.exit);
    env(g, t, [[0.9, 0.16], [T.warp - 0.2, 0.08], [T.exit, 0.0001]]);
    o.connect(f).connect(g).connect(out);
    o.start(t);
    o.stop(t + T.exit + 0.1);
    // 跃迁：噪声呼啸（带通扫频）
    const n = a.createBufferSource(), bp = a.createBiquadFilter(), ng = a.createGain();
    n.buffer = noiseBuffer(a, T.exit);
    bp.type = 'bandpass';
    bp.Q.value = 1.2;
    bp.frequency.setValueAtTime(300, t + T.charge);
    bp.frequency.exponentialRampToValueAtTime(3200, t + T.warp - 0.4);
    bp.frequency.exponentialRampToValueAtTime(500, t + T.exit);
    env(ng, t + T.charge - 0.1, [[0.4, 0.35], [T.warp - T.charge - 0.2, 0.25], [T.exit - T.charge, 0.0001]]);
    n.connect(bp).connect(ng).connect(out);
    n.start(t);
    // 跃迁瞬间一下低音冲击
    const b = a.createOscillator(), bg = a.createGain();
    b.type = 'sine';
    b.frequency.setValueAtTime(80, t + T.charge);
    b.frequency.exponentialRampToValueAtTime(28, t + T.charge + 0.9);
    env(bg, t + T.charge, [[0.02, 0.6], [0.9, 0.0001]]);
    b.connect(bg).connect(out);
    b.start(t + T.charge);
    b.stop(t + T.charge + 1);
    // 抵达：两声柔和的和弦
    for (const [freq, delay] of [[523.25, 0], [783.99, 0.12], [1046.5, 0.24]]) {
      const c = a.createOscillator(), cg = a.createGain();
      c.type = 'sine';
      c.frequency.value = freq;
      env(cg, t + T.exit + delay, [[0.05, 0.08], [1.4, 0.0001]]);
      c.connect(cg).connect(out);
      c.start(t + T.exit + delay);
      c.stop(t + T.exit + delay + 1.5);
    }
  }

  // ---------- 飞行仪表文字 ----------
  const hud = document.getElementById('flightHud');
  function hudText(t) {
    if (t < T.charge) return '引擎充能 ' + Math.round(t / T.charge * 100) + '%';
    if (t < T.warp) return '曲率跃迁 · 曲率 ' + (1 + 8.6 * smooth(T.charge, T.warp - 0.3, t)).toFixed(1);
    if (t < T.exit) return '脱离跃迁';
    return '抵达目的地 · VRC 素材库';
  }

  // ---------- 主循环 ----------
  let last = 0, startAt = performance.now(), raf = 0, frameDt = 0.016;
  function frame(now) {
    const time = (now - startAt) / 1000;
    const dt = Math.min(0.05, last ? (now - last) / 1000 : 0.016);
    last = now;
    frameDt = dt;
    // 太卡（平均一帧超过 30 毫秒）就降低分辨率，最低到 0.6 倍
    perf.sum += dt; perf.n++;
    if (perf.n === 45) {
      if (perf.sum / perf.n > 0.03 && perf.scale > 0.6) { perf.scale = Math.max(0.6, perf.scale * 0.8); resize(); }
      perf.sum = 0; perf.n = 0;
    }
    look.x += (look.tx - look.x) * 0.05;
    look.y += (look.ty - look.y) * 0.05;
    const t = flight.on ? (now - flight.t0) / 1000 : 0;
    const st = state(t);
    const list = stepStars(dt, st, time);
    if (gl) renderGL(time, st, list); else render2D(time, st, list);
    const sx = (Math.random() * 2 - 1) * st.shake, sy = (Math.random() * 2 - 1) * st.shake;
    canvas.style.transform = st.shake > 0.05 ? 'translate(' + sx.toFixed(1) + 'px,' + sy.toFixed(1) + 'px) scale(1.02)' : '';
    if (flight.on) {
      document.getElementById('warpFlash').style.opacity = Math.max(st.flash, st.white).toFixed(3);
      if (hud) hud.textContent = hudText(t);
      if (t >= T.end && !flight.left) leave();
    }
    raf = requestAnimationFrame(frame);
  }
  function leave() {
    flight.left = true;
    document.getElementById('warpFlash').style.opacity = '1';
    if (flight.done) flight.done();
  }

  resize();
  if (!initGL()) ctx = canvas.getContext('2d');
  // 减少动态效果：只画一帧静止的星空（改窗口大小时重画）
  const still = () => { frame(performance.now()); cancelAnimationFrame(raf); };
  addEventListener('resize', () => { resize(); if (calm) still(); });
  addEventListener('pointermove', (e) => {
    if (e.pointerType !== 'mouse') return;
    look.tx = e.clientX / innerWidth * 2 - 1;
    look.ty = e.clientY / innerHeight * 2 - 1;
  });
  if (calm) still();
  else raf = requestAnimationFrame(frame);

  // 页面隐藏时停下（省电），回来接着画
  document.addEventListener('visibilitychange', () => {
    if (calm || flight.on) return;
    if (document.hidden) cancelAnimationFrame(raf);
    else { last = 0; raf = requestAnimationFrame(frame); }
  });

  function skip() {
    if (!flight.on || flight.left) return;
    leave();
  }

  window.warpDrive = {
    renderer: gl ? 'webgl' : '2d',
    hasShip: Boolean(prog.ship), // 软件渲染、不支持 highp 或着色器编译失败时没有飞船，只显示星空
    software,
    // launch：登录成功后起飞，飞完（或跳过）调用 done
    launch(done) {
      if (calm) { done(); return; }
      flight.on = true;
      flight.t0 = performance.now();
      flight.done = done;
      document.body.classList.add('launching');
      playWarp();
      setTimeout(() => {
        addEventListener('pointerdown', skip);
        addEventListener('keydown', skip);
      }, 300);
    },
    soundOn,
    setSound(on) {
      try { localStorage.setItem('vrclib.loginSound', on ? '1' : '0'); } catch (e) { /* 存不了就只管这一次 */ }
      if (on) audio();
    },
  };
})();
