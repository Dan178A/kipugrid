<script setup lang="ts">
import { ref } from 'vue'
import type { FieldDef } from '~/utils/types'
import { coerceRecord, validateRecord } from '~/utils/validation'

const props = withDefaults(
  defineProps<{
    fields: FieldDef[]
    modelValue: Record<string, unknown>
    submitting?: boolean
    submitLabel?: string
  }>(),
  { submitting: false, submitLabel: 'Guardar' },
)

const emit = defineEmits<{
  'update:modelValue': [value: Record<string, unknown>]
  submit: [payload: Record<string, unknown>]
}>()

const errors = ref<Record<string, string>>({})

function update(key: string, value: unknown) {
  errors.value = Object.fromEntries(
    Object.entries(errors.value).filter(([fieldKey]) => fieldKey !== key),
  )
  emit('update:modelValue', { ...props.modelValue, [key]: value })
}

function onText(key: string, event: Event) {
  update(key, (event.target as HTMLInputElement).value)
}

function onNumber(key: string, event: Event) {
  const raw = (event.target as HTMLInputElement).value
  update(key, raw === '' ? null : raw)
}

function onBoolean(key: string, event: Event) {
  update(key, (event.target as HTMLInputElement).checked)
}

function submit() {
  const found = validateRecord(props.fields, props.modelValue)
  errors.value = found
  if (Object.keys(found).length > 0) return
  emit('submit', coerceRecord(props.fields, props.modelValue))
}
</script>

<template>
  <form class="grid gap-4 md:grid-cols-2" novalidate @submit.prevent="submit">
    <div v-for="field in fields" :key="field.key" class="flex flex-col gap-1">
      <label class="text-xs font-semibold uppercase tracking-wide text-stone-500" :for="`field-${field.key}`">
        {{ field.label }}
        <span v-if="field.config?.required" class="text-red-600">*</span>
      </label>

      <input
        v-if="field.data_type === 'boolean'"
        :id="`field-${field.key}`"
        type="checkbox"
        class="h-4 w-4 accent-amber-600"
        :checked="modelValue[field.key] === true"
        @change="onBoolean(field.key, $event)"
      >

      <select
        v-else-if="field.data_type === 'enum'"
        :id="`field-${field.key}`"
        class="kipu-input"
        :value="(modelValue[field.key] as string) ?? ''"
        @change="onText(field.key, $event)"
      >
        <option value="">—</option>
        <option v-for="option in field.config?.options ?? []" :key="option" :value="option">
          {{ option }}
        </option>
      </select>

      <input
        v-else-if="field.data_type === 'number'"
        :id="`field-${field.key}`"
        class="kipu-input"
        type="number"
        step="any"
        :value="(modelValue[field.key] as string) ?? ''"
        @input="onNumber(field.key, $event)"
      >

      <input
        v-else-if="field.data_type === 'date'"
        :id="`field-${field.key}`"
        class="kipu-input"
        type="date"
        :value="(modelValue[field.key] as string) ?? ''"
        @input="onText(field.key, $event)"
      >

      <input
        v-else
        :id="`field-${field.key}`"
        class="kipu-input"
        type="text"
        :value="(modelValue[field.key] as string) ?? ''"
        @input="onText(field.key, $event)"
      >

      <p v-if="errors[field.key]" class="text-xs text-red-700">{{ errors[field.key] }}</p>
    </div>

    <div class="md:col-span-2">
      <button class="kipu-button kipu-button-primary" type="submit" :disabled="submitting">
        {{ submitting ? 'Guardando…' : submitLabel }}
      </button>
    </div>
  </form>
</template>
