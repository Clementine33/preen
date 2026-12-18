<script setup lang="ts">
import { CircleArrowUp } from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import { ref } from 'vue'
import { Button } from '@/components/ui/button'
import { readUpdateNotice, saveUpdateNotice } from '@/composables/use-update-notice'
import { useApiClient } from '@/lib/api/client'
import { healthQueryOptions } from '@/queries/health'
import { updateCheckQueryOptions } from '@/queries/update-check'
import SettingsField from './SettingsField.vue'
import SwitchRow from './SwitchRow.vue'

const REPO_URL = 'https://github.com/Clementine33/preen'

/**
 * 关于: the product name, the server's build version (`GET /health`) with a
 * link to a newer release when the update check found one, this browser's
 * switch for announcing it at launch, the repository link and the licence.
 */
const api = useApiClient()
const health = useQuery(healthQueryOptions(api))
const updateCheck = useQuery(updateCheckQueryOptions(api))

const noticeEnabled = ref(readUpdateNotice())
function toggleNotice() {
  noticeEnabled.value = !noticeEnabled.value
  saveUpdateNotice(noticeEnabled.value)
}
</script>

<template>
  <div data-testid="settings-about">
    <SettingsField id="about-name" label="应用"><span class="flex min-h-7 items-center">Preen</span></SettingsField>
    <SettingsField id="about-version" label="版本">
      <div class="flex min-h-7 items-center">
        <span data-testid="about-version">{{ health.data.value?.version ?? '—' }}</span>
        <a
          v-if="updateCheck.data.value?.state === 'available'"
          :href="updateCheck.data.value.release_url"
          target="_blank"
          rel="noopener noreferrer"
          :title="`有新版本 ${updateCheck.data.value.latest_version}`"
          :aria-label="`有新版本 ${updateCheck.data.value.latest_version}`"
          class="ml-2 inline-flex align-middle text-primary hover:opacity-80 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          data-testid="about-update"
        >
          <CircleArrowUp class="size-4" aria-hidden="true" />
        </a>
        <Button v-if="health.isError.value" size="xs" variant="outline" class="ml-2" @click="health.refetch()">重试</Button>
      </div>
    </SettingsField>
    <SettingsField id="about-update-notice" label="更新提示">
      <SwitchRow label="启动时提示新版本" :checked="noticeEnabled" testid="about-update-notice-switch" @change="toggleNotice" />
    </SettingsField>
    <SettingsField id="about-repo" label="项目仓库">
      <Button as="a" size="sm" variant="outline" :href="REPO_URL" target="_blank" rel="noopener noreferrer" data-testid="about-repo">GitHub</Button>
    </SettingsField>
    <SettingsField id="about-license" label="许可证"><span class="flex min-h-7 items-center">GPL-3.0</span></SettingsField>
  </div>
</template>
