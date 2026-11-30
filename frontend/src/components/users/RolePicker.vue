<template>
  <div>
    <label class="label">Rollen</label>
    <div class="space-y-1.5">
      <label v-for="r in roles" :key="r.id" class="flex items-start gap-2 text-sm cursor-pointer">
        <input type="checkbox" class="mt-0.5" :checked="modelValue.includes(r.id)" @change="toggle(r.id, $event.target.checked)" />
        <span>
          <span class="font-medium">{{ r.label }}</span>
          <span class="block text-xs text-gray-500 dark:text-slate-400">{{ r.description }}</span>
        </span>
      </label>
    </div>
    <p v-if="!modelValue.length" class="text-xs text-amber-600 dark:text-amber-300 mt-2">
      Ohne Rolle kann sich das Konto anmelden, sieht aber nur den Hinweis zur Freischaltung.
    </p>
  </div>
</template>

<script setup>
const props = defineProps({
  modelValue: { type: Array, default: () => [] },
  roles: { type: Array, default: () => [] },
})
const emit = defineEmits(['update:modelValue'])

function toggle(id, on) {
  const set = new Set(props.modelValue)
  if (on) set.add(id)
  else set.delete(id)
  emit('update:modelValue', props.roles.map((r) => r.id).filter((x) => set.has(x)))
}
</script>
