<script setup lang="ts">
import { computed, ref } from 'vue'
import { useData, withBase } from 'vitepress'
import afdianImage from '../../../native/static/docs/afdian-support.png'
import desktopImage from './assets/library-desktop.webp'

const webImage = 'https://raw.githubusercontent.com/hazyshore/vrc-library/0e0cba51073cc0f25ccd0f472b3e9e7129324685/website/.vitepress/theme/assets/library-web.png'
const { theme } = useData<{ productVersion: string }>()
const preview = ref<'desktop' | 'web'>('desktop')
const previewOptions = [
  { id: 'desktop', label: 'Windows 桌面版' },
  { id: 'web', label: 'Web 界面' },
] as const
const screenshot = computed(() => preview.value === 'desktop'
  ? {
      src: desktopImage,
      width: 1516,
      height: 967,
      alt: 'Windows 桌面版实机截图，左侧是模型分类树，右侧是带商品封面的素材卡片',
      caption: 'Windows 桌面版实机截图',
    }
  : {
      src: webImage,
      width: 2460,
      height: 1278,
      alt: 'Web 界面实机截图，左侧是素材分类，右侧是多模型适配衣服的素材卡片',
      caption: 'Web 界面实机截图',
    },
)

const features = [
  {
    title: '按适配模型找素材',
    description: '用封面浏览模型、服装与贴图，按适配模型、分类、标签或店铺筛选。打开卡片就能看包内图片、TXT 和 PDF。',
    label: '素材整理教程',
    link: '/guide/asset-organization.html',
  },
  {
    title: '核对 BOOTH 来源',
    description: '关联 BOOTH 商品，补齐封面和说明。连接自己的账号后，可以核对购买和礼物记录。',
    label: 'BOOTH 使用教程',
    link: '/guide/#booth-与商品来源',
  },
  {
    title: '导入 Unity 工程',
    description: '在 Windows 桌面版打开已有 VCC 或 ALCOM 工程，管理 VPM 软件包，再把选中的 UnityPackage 导入目标工程。',
    label: 'Unity 导入教程',
    link: '/guide/unity-workflows.html#从素材库导入',
  },
  {
    title: '制作搭配图',
    description: '把素材卡片、部位连线和商品二维码放到模型截图上，可导出图片或动效视频，也能复制素材清单。',
    label: '搭配图教程',
    link: '/guide/outfit-board.html',
  },
]

const platforms = [
  {
    name: 'Windows 桌面版',
    requirement: 'Windows x64',
    description: '打开本机素材目录，或连接已有的素材库服务器。',
    link: '/install/windows.html',
  },
  {
    name: '飞牛 fnOS',
    requirement: 'x86-64 NAS',
    description: '在飞牛应用中心安装 FPK，再授权素材目录。',
    link: '/install/fnos.html',
  },
  {
    name: 'Docker',
    requirement: 'Linux x86-64',
    description: '用 Docker Compose 部署，挂载素材和数据目录。',
    link: '/install/docker.html',
  },
]
</script>

<template>
  <div class="library-home">
    <section class="library-hero" aria-labelledby="library-title">
      <div class="library-shell hero-grid">
        <div class="hero-copy">
          <p class="product-name">
            <span>VRC 素材库</span>
            <a class="product-version" :href="withBase('/changelog.html')" :aria-label="'查看 ' + theme.productVersion + ' 的更新历史'">
              {{ theme.productVersion }}
            </a>
          </p>
          <h1 id="library-title">VRChat 素材，<br class="hero-break">从收藏到改模</h1>
          <p class="hero-description">
            在电脑或 NAS 上浏览模型、衣装和贴图，核对 BOOTH 商品来源，再从 Windows 桌面版把选好的素材导入 Unity。
          </p>
          <div class="hero-actions">
            <a class="hero-button primary-button" :href="withBase('/quick-start.html')">快速开始 <span aria-hidden="true">→</span></a>
            <a class="hero-button secondary-button" :href="withBase('/install/')">安装与部署</a>
          </div>
        </div>

        <figure class="preview-frame">
          <div class="preview-controls" role="group" aria-label="选择预览界面">
            <button
              v-for="option in previewOptions"
              :key="option.id"
              type="button"
              :aria-pressed="preview === option.id"
              aria-controls="app-preview"
              @click="preview = option.id"
            >
              {{ option.label }}
            </button>
          </div>
          <div id="app-preview" class="preview-screen" :style="preview === 'web' ? { aspectRatio: screenshot.width + ' / ' + screenshot.height } : undefined">
            <img
              :src="screenshot.src"
              :width="screenshot.width"
              :height="screenshot.height"
              :alt="screenshot.alt"
              fetchpriority="high"
              decoding="async"
            >
          </div>
          <figcaption>
            <span>{{ screenshot.caption }}</span>
            <a :href="screenshot.src" target="_blank" rel="noopener noreferrer">
              查看大图 <span aria-hidden="true">↗</span>
            </a>
          </figcaption>
        </figure>
      </div>
    </section>

    <section class="library-shell feature-section" aria-labelledby="features-title">
      <h2 id="features-title">素材库能做什么</h2>
      <div class="feature-grid">
        <article v-for="feature in features" :key="feature.title" class="feature">
          <h3>{{ feature.title }}</h3>
          <p>{{ feature.description }}</p>
          <a class="text-link" :href="withBase(feature.link)">
            {{ feature.label }} <span aria-hidden="true">→</span>
          </a>
        </article>
      </div>
    </section>

    <section class="platform-section" aria-labelledby="platform-title">
      <div class="library-shell platform-grid">
        <h2 id="platform-title">在哪运行素材库？</h2>
        <ul class="platform-list">
          <li v-for="platform in platforms" :key="platform.name">
            <a :href="withBase(platform.link)">
              <div class="platform-name">
                <strong>{{ platform.name }}</strong>
                <span>{{ platform.requirement }}</span>
              </div>
              <p>{{ platform.description }}</p>
              <span class="platform-arrow" aria-hidden="true">↗</span>
            </a>
          </li>
        </ul>
      </div>
    </section>

    <div class="library-shell project-details">
      <section class="project-notice" aria-labelledby="usage-notice">
        <h2 id="usage-notice">使用边界与免责声明</h2>
        <p>
          <strong>请尊重创作者的素材授权。</strong> 购买、收礼、免费下载或给朋友开账号，都不会自动扩大素材许可。开通成员下载、转发咒语或让机器人向群聊发图、发文件前，请确认作者允许该内容以这种方式提供给这些接收者。仅供浏览时请关闭原件下载，只做机器人查询时优先回复官方商品页。
        </p>
        <p>在适用法律允许的范围内，项目作者、维护者及贡献者不因提供本软件而对第三方自行上传、共享或转发素材引发的侵权争议或损失承担责任。自托管实例和机器人由其实际运营者管理。</p>
        <a class="text-link" :href="withBase('/guide/usage-notice.html')">
          完整声明与权利反馈说明 <span aria-hidden="true">→</span>
        </a>
      </section>

      <section class="project-support" aria-labelledby="afdian">
        <h2 id="afdian">爱发电</h2>
        <p>如果 VRC 素材库帮到了你，欢迎通过爱发电支持项目的开发和维护。</p>
        <a class="support-link" href="https://afdian.com/a/hazyshore">
          <img :src="afdianImage" width="276" height="96" alt="在爱发电支持 hazyshore" loading="lazy" decoding="async">
        </a>
      </section>
    </div>
  </div>
</template>
