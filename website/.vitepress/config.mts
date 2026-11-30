import { copyFileSync, readFileSync, writeFileSync } from 'node:fs'
import { join, posix } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitepress'

const repository = 'https://github.com/hazyshore/vrc-library'
const productVersion = 'v' + readFileSync(new URL('../../VERSION', import.meta.url), 'utf8').trim()
const icon = readFileSync(new URL('../../native/static/icon.svg', import.meta.url), 'utf8')
const logo = 'data:image/svg+xml;base64,' + Buffer.from(icon).toString('base64')
const sourcePages = {
  'GUIDE.md': '/guide/',
  'docs/asset-organization.md': '/guide/asset-organization',
  'docs/source-gpt.md': '/guide/source-gpt',
  'docs/store-browser.md': '/guide/store-browser',
  'docs/unity-workflows.md': '/guide/unity-workflows',
  'docs/baidu-netdisk.md': '/guide/baidu-netdisk',
  'docs/app-updates.md': '/guide/app-updates',
  'native/static/docs/usage-notice.md': '/guide/usage-notice',
  'CHANGELOG.md': '/changelog',
}

const includedSources = new Map(
  Object.entries(sourcePages).map(([source, route]) => [
    route.slice(1).replace(/\/$/, '/index') + '.md',
    source,
  ]),
)

const guideItems = [
  { text: '使用指南', link: '/guide/' },
  { text: '素材识别与整理', link: '/guide/asset-organization' },
  { text: 'Unity 工程与改模', link: '/guide/unity-workflows' },
  { text: '百度网盘导入', link: '/guide/baidu-netdisk' },
  { text: '账号与分享', link: '/guide/accounts' },
]
const sideToolItems = [
  { text: '侧栏工具一览', link: '/guide/sidebar-tools' },
  { text: '搭配图', link: '/guide/outfit-board' },
  { text: '公告板', link: '/guide/announcements' },
  { text: '浏览（标签、店铺、模型）', link: '/guide/browse' },
  { text: '以图搜源', link: '/guide/image-source' },
  { text: '照图找件', link: '/guide/find-parts' },
  { text: 'BOOTH 已购与免费鸡蛋', link: '/guide/booth-owned' },
  { text: 'BOOTH 商店', link: '/guide/store-browser' },
]
const installItems = [
  { text: '安装与部署', link: '/install/' },
  { text: 'Windows 桌面版', link: '/install/windows' },
  { text: '飞牛 fnOS', link: '/install/fnos' },
  { text: 'Docker 部署', link: '/install/docker' },
  { text: '应用版本检查', link: '/guide/app-updates' },
]
const developmentItems = [
  { text: '基本流程', link: '/development/' },
  { text: '环境配置', link: '/development/environment' },
  { text: '开始开发', link: '/development/start' },
  { text: '本地编译', link: '/development/build' },
  { text: '文档网站', link: '/development/website' },
]
const featureGroups = [
  { text: '侧栏工具', items: sideToolItems },
  { text: '素材管理与设置', items: guideItems },
]

export default defineConfig({
  lang: 'zh-CN',
  title: 'VRC 素材库',
  description: '在电脑或 NAS 上整理 VRChat 模型、衣装与贴图，核对 BOOTH 来源，并从 Windows 桌面版导入 Unity。',
  base: process.env.VRC_LIBRARY_SITE_BASE || '/',
  srcExclude: ['README.md'],
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: logo }],
  ],
  vite: {
    server: {
      fs: {
        allow: [
          fileURLToPath(new URL('../', import.meta.url)),
          fileURLToPath(new URL('../../docs/readme/', import.meta.url)),
          fileURLToPath(new URL('../../native/static/docs/afdian-support.png', import.meta.url)),
        ],
      },
    },
  },
  markdown: {
    config(md) {
      const renderLink = md.renderer.rules.link_open!

      // Included pages keep their original relative links in the repository.
      // Resolve them from the source file before VitePress adds the site base.
      md.renderer.rules.link_open = (tokens, index, options, env, self) => {
        const source = includedSources.get(env.relativePath)
        const href = tokens[index].attrGet('href')
        if (source && href && !/^(?:[a-z][a-z\d+.-]*:|[/#])/i.test(href)) {
          const [file, fragment] = href.split('#', 2)
          const target = posix.join(posix.dirname(source), file)
          const localRoute = sourcePages[target as keyof typeof sourcePages]
          const suffix = fragment ? '#' + fragment : ''
          tokens[index].attrSet(
            'href',
            (localRoute || repository + '/blob/main/' + target) + suffix,
          )
        }
        return renderLink(tokens, index, options, env, self)
      }
    },
  },
  buildEnd({ outDir }) {
    copyFileSync(new URL('../../release-feed.json', import.meta.url), join(outDir, 'release-feed.json'))
    const versionText = productVersion.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
    const labelWidth = 52
    const valueWidth = productVersion.length * 7 + 12
    const width = labelWidth + valueWidth
    const badge = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="20" role="img">
  <title>Version ${versionText}</title>
  <defs><clipPath id="badge"><rect width="${width}" height="20" rx="3"/></clipPath></defs>
  <g clip-path="url(#badge)">
    <rect width="${labelWidth}" height="20" fill="#555"/>
    <rect x="${labelWidth}" width="${valueWidth}" height="20" fill="#b72c47"/>
    <g fill="#fff" text-anchor="middle" font-family="Verdana, sans-serif" font-size="11">
      <text x="${labelWidth / 2}" y="14">Version</text>
      <text x="${labelWidth + valueWidth / 2}" y="14">${versionText}</text>
    </g>
  </g>
</svg>`
    writeFileSync(join(outDir, 'version.svg'), badge)
  },
  themeConfig: {
    productVersion,
    logo,
    nav: [
      { text: '首页', link: '/', activeMatch: '^/$' },
      { text: '快速开始', link: '/quick-start' },
      { text: '部署', items: installItems, activeMatch: '^/(install/|guide/app-updates)' },
      {
        text: '功能说明',
        items: featureGroups,
        activeMatch: '^/guide/(?!app-updates)',
      },
      { text: '参与开发', items: developmentItems, activeMatch: '^/development/' },
      { text: '更新历史', link: '/changelog' },
      { text: '常见问题', link: '/faq' },
    ],
    sidebar: [
      { text: '快速开始', link: '/quick-start' },
      { text: '部署', items: installItems },
      ...featureGroups,
      { text: '参与开发', items: developmentItems },
      {
        text: '发布与帮助',
        items: [
          { text: '更新历史', link: '/changelog' },
          { text: '常见问题', link: '/faq' },
          { text: '使用边界与免责声明', link: '/guide/usage-notice' },
        ],
      },
    ],
    search: {
      provider: 'local',
      options: {
        translations: {
          button: { buttonText: '搜索文档', buttonAriaLabel: '搜索文档' },
          modal: {
            displayDetails: '显示搜索结果详情',
            resetButtonTitle: '清除搜索',
            backButtonTitle: '返回',
            noResultsText: '找不到相关内容',
            footer: { selectText: '选择', navigateText: '切换', closeText: '关闭' },
          },
        },
      },
    },
    socialLinks: [
      { icon: 'github', link: repository },
      { icon: 'discord', link: 'https://discord.gg/YyeZAypWxG', ariaLabel: 'Discord 社区' },
    ],
    footer: {
      message: '<a href="' + repository + '">GitHub</a>',
      copyright: 'VRC 素材库由 hazyshore 维护',
    },
    outline: { label: '本页目录' },
    docFooter: { prev: '上一页', next: '下一页' },
    darkModeSwitchLabel: '深色模式',
    lightModeSwitchTitle: '切换到浅色模式',
    darkModeSwitchTitle: '切换到深色模式',
    sidebarMenuLabel: '文档导航',
    mobileMenuLabel: '菜单',
    returnToTopLabel: '返回顶部',
    langMenuLabel: '选择语言',
    skipToContentLabel: '跳到正文',
  },
})
