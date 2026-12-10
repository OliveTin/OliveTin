<template>
  <ActionButton
    v-if="component.type == 'link'"
    :key="component.action?.bindingId || component.title"
    :action-data="component.action"
    :css-class="component.cssClass"
  />

  <DashboardComponentDirectory
    v-else-if="component.type == 'directory'"
    :component="component"
  />

  <DashboardComponentDisplay
    v-else-if="component.type == 'display'"
    :component="component"
  />

  <DashboardComponentMostRecentExecution
    v-else-if="component.type == 'stdout-most-recent-execution'"
    :component="component"
  />

  <template v-else-if="component.type == 'fieldset'">
    <template
      v-for="(subcomponent, index) in component.contents"
      :key="dashboardComponentKey(subcomponent, index, component.contents)"
    >
      <DashboardComponent :component="subcomponent" />
    </template>
  </template>

  <div v-else>
    OTHER: {{ component.type }}
    {{ component }}
  </div>
</template>

<script setup>
import ActionButton from '../ActionButton.vue'
import DashboardComponentMostRecentExecution from './DashboardComponentMostRecentExecution.vue'
import DashboardComponentDirectory from './DashboardComponentDirectory.vue'
import DashboardComponentDisplay from './DashboardComponentDisplay.vue'
import { dashboardComponentKey } from './dashboardComponentKey.mjs'

defineProps({
  component: {
    type: Object,
    required: true
  }
})
</script>
