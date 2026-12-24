<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAuthStore } from '@/stores/auth'
import { useTeams } from './state'
import { useTeamText } from './text'
import { takeInvitation } from './invite'
import TeamList from './TeamList.vue'
import Workspace from './Workspace.vue'
import AdminTeams from './AdminTeams.vue'
import './teams.css'

const auth = useAuthStore()
const route = useRoute()
const directory = useTeams()
const admin = computed(() => route.name === 'AdminTeams')
const id = computed(() => Number(route.params.id))
const invitation = ref(takeInvitation())
const t = useTeamText()
</script>

<template>
  <AppLayout>
    <div class="team-page">
      <p v-if="auth.isSimpleMode && !admin" role="alert">{{ t.disabledHint }}</p>
      <template v-else-if="admin && auth.isAdmin">
        <Workspace v-if="route.params.id" :key="'admin-' + route.params.id" :id="id" admin />
        <AdminTeams v-else />
      </template>
      <template v-else-if="!admin && directory.enabled">
        <Workspace v-if="route.params.id" :key="route.params.id.toString()" :id="id" />
        <TeamList v-else :invitation="invitation" @consumed="invitation = ''" />
      </template>
      <div v-else class="team-panel team-row">
        <p role="status">{{ directory.error ? t.failed : directory.loading ? t.loading : t.disabledHint }}</p>
        <button class="btn btn-secondary" :disabled="directory.loading" @click="directory.refresh()">{{ t.retry }}</button>
      </div>
    </div>
  </AppLayout>
</template>
