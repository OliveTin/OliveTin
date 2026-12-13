<template>
  <span class="action-icon-glyph">
    <HugeiconsIcon
      v-if="hugeiconsModel"
      :icon="hugeiconsModel"
      width="1em"
      height="1em"
      class="action-icon-glyph-svg"
    />
    <!-- eslint-disable vue/no-v-html -- intentional: action icons may use HTML / custom-webui <img> -->
    <span
      v-else-if="textGlyph.isHtml"
      v-html="textGlyph.content"
    />
    <!-- eslint-enable vue/no-v-html -->
    <span
      v-else
      v-text="textGlyph.content"
    />
  </span>
</template>

<script setup>
import { computed } from 'vue'
import { HugeiconsIcon } from '@hugeicons/vue'
import { CommandLineIcon } from '@hugeicons/core-free-icons'
import { resolveTextGlyph } from './actionIconGlyphHelpers.mjs'

const hugeiconsPrefix = 'hugeicons:'

/** Maps config values like hugeicons:CommandLineIcon to Hugeicons icon definitions. */
const hugeiconsRegistry = {
  CommandLineIcon
}

const props = defineProps({
  glyph: {
    type: String,
    required: false,
    default: ''
  }
})

const hugeiconsModel = computed(() => {
  if (!props.glyph) {
    return CommandLineIcon
  }

  if (!props.glyph.startsWith(hugeiconsPrefix)) {
    return null
  }

  const name = props.glyph.slice(hugeiconsPrefix.length)
  const iconModel = hugeiconsRegistry[name]

  return iconModel ?? CommandLineIcon
})

const textGlyph = computed(() => {
  if (hugeiconsModel.value) {
    return { isHtml: false, content: '' }
  }

  return resolveTextGlyph(props.glyph)
})
</script>

<style scoped>
.action-icon-glyph {
	display: inline-flex;
	vertical-align: middle;
	align-items: center;
	justify-content: center;
}

.action-icon-glyph-svg {
	vertical-align: middle;
}
</style>
