<script setup lang="ts">
defineProps<{
  src: string
  alt: string
  caption: string
  width: number
  height: number
}>()
</script>

<template>
  <figure class="guide-screenshot">
    <a :href="src" target="_blank" rel="noopener noreferrer" :aria-label="'查看大图 ' + alt">
      <img :src="src" :alt="alt" :width="width" :height="height" loading="lazy" decoding="async">
    </a>
    <figcaption>{{ caption }} <span>点图查看大图 ↗</span></figcaption>
  </figure>
</template>

<style scoped>
.guide-screenshot {
  margin-block: 20px 28px;
}

.guide-screenshot a {
  display: block;
  border: 1px solid var(--vp-c-divider);
  border-radius: 10px;
  background: var(--vp-c-bg-soft);
}

.guide-screenshot a:focus-visible {
  outline: 2px solid var(--vp-c-brand-1);
  outline-offset: 3px;
}

.guide-screenshot img {
  display: block;
  width: 100%;
  height: auto;
  margin: 0;
  border-radius: inherit;
}

.guide-screenshot figcaption {
  margin-top: 8px;
  color: var(--vp-c-text-2);
  font-size: 13px;
  line-height: 1.6;
}

.guide-screenshot figcaption span {
  color: var(--vp-c-brand-1);
  white-space: nowrap;
}
</style>
