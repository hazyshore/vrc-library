import { h } from 'vue'
import { withBase, type Theme } from 'vitepress'
import DefaultTheme from 'vitepress/theme'
import HomePage from './HomePage.vue'
import './theme.css'

const movedSections: Record<string, string> = {
  '/development/#environment': '/development/environment.html',
  '/development/#build': '/development/build.html',
  '/development/#website': '/development/website.html',
  '/install/#windows': '/install/windows.html',
  '/install/#fnos': '/install/fnos.html',
  '/install/#docker': '/install/docker.html',
  '/guide/sidebar-tools.html#notice': '/guide/announcements.html',
  '/guide/sidebar-tools.html#browse': '/guide/browse.html',
  '/guide/image-tools.html#source': '/guide/image-source.html',
  '/guide/image-tools.html#parts': '/guide/find-parts.html',
}

export default {
  extends: DefaultTheme,
  Layout: () => h(DefaultTheme.Layout, null, {
    'home-hero-before': () => h(HomePage),
  }),
  enhanceApp({ router }) {
    if (typeof window === 'undefined') return

    const beforeRouteChange = router.onBeforeRouteChange
    router.onBeforeRouteChange = async (to) => {
      if (await beforeRouteChange?.(to) === false) return false

      const url = new URL(to, window.location.href)
      const path = url.pathname.slice(withBase('/').length - 1).replace(/\/index\.html$/, '/')
      const target = movedSections[path + url.hash]
      if (target) {
        window.location.replace(withBase(target) + url.search)
        return false
      }
    }
  },
} satisfies Theme
