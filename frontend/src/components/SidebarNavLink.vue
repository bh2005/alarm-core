<template>
  <router-link v-slot="{ href, navigate, isActive, isExactActive }" :to="link.to" custom>
    <a
      :href="href"
      @click="navigate"
      class="flex items-center gap-[9px] px-2.5 py-2 rounded-[7px] transition-colors text-[13.5px] font-medium w-full"
      :class="active(isActive, isExactActive)
        ? 'bg-white/[.14] text-white'
        : 'text-white/70 hover:text-white hover:bg-white/10'"
      :title="collapsed ? link.label : undefined"
    >
      <svg class="w-[17px] h-[17px] flex-shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
        <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.75" :d="link.icon"/>
      </svg>
      <span v-if="!collapsed" class="truncate">{{ link.label }}</span>
    </a>
  </router-link>
</template>

<script setup>
const props = defineProps({
  link:      { type: Object,  required: true },
  collapsed: { type: Boolean, default: false },
})

function active(isActive, isExactActive) {
  return props.link.exact ? isExactActive : isActive
}
</script>
