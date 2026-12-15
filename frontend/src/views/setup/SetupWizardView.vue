<template>
  <main class="flex min-h-screen items-center justify-center bg-muted px-4 py-6 sm:py-10">
    <div class="w-full min-w-0 max-w-2xl [overflow-wrap:anywhere]">
      <div class="mb-6 text-center">
        <div class="mb-3 inline-flex size-14 items-center justify-center rounded-[var(--su-panel-radius)] bg-default text-primary shadow-sm ring ring-default">
          <Icon name="cog" size="xl" aria-hidden="true" />
        </div>
        <h1 class="text-2xl font-semibold tracking-tight text-highlighted sm:text-3xl">{{ t('setup.title') }}</h1>
        <p class="mt-2 text-sm text-muted sm:text-base">{{ t('setup.description') }}</p>
      </div>

      <ol class="mb-6 grid grid-cols-4" :aria-label="t('setup.title')">
        <li
          v-for="(step, index) in steps"
          :key="step.id"
          :aria-current="currentStep === index ? 'step' : undefined"
          class="relative flex flex-col items-center gap-2 text-center"
        >
          <span
            v-if="index < steps.length - 1"
            aria-hidden="true"
            class="absolute left-1/2 top-4 h-0.5 w-full sm:top-5"
            :class="currentStep > index ? 'bg-primary' : 'bg-accented'"
          ></span>
          <span
            class="relative flex size-8 items-center justify-center rounded-full text-sm font-semibold sm:size-10"
            :class="[
              currentStep >= index ? 'bg-primary text-[var(--sources-button-foreground)]' : 'bg-elevated text-muted',
              currentStep === index && 'ring-4 ring-primary/20'
            ]"
          >
            <Icon v-if="currentStep > index" name="check" size="md" :stroke-width="2" aria-hidden="true" />
            <span v-else>{{ index + 1 }}</span>
          </span>
          <span
            class="sr-only text-sm font-medium sm:not-sr-only sm:px-1"
            :class="currentStep >= index ? 'text-highlighted' : 'text-muted'"
          >
            {{ step.title }}
          </span>
        </li>
      </ol>

      <section class="card p-4 sm:p-8" aria-labelledby="setup-step-title">
        <div class="mb-6 text-center">
          <h2
            id="setup-step-title"
            ref="stepTitle"
            tabindex="-1"
            class="scroll-mt-4 rounded-sm text-lg font-semibold text-highlighted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary sm:text-xl"
          >
            {{ steps[currentStep].title }}
          </h2>
          <p class="mt-1 text-sm leading-6 text-muted">{{ steps[currentStep].description }}</p>
        </div>

        <!-- Step 1: Database -->
        <div v-if="currentStep === 0" class="space-y-6">
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label for="setup-database-host" class="input-label">{{ t('setup.database.host') }}</label>
              <input
                id="setup-database-host"
                v-model="formData.database.host"
                type="text"
                class="input text-base sm:text-sm"
                placeholder="localhost"
              />
            </div>
            <div>
              <label for="setup-database-port" class="input-label">{{ t('setup.database.port') }}</label>
              <input
                id="setup-database-port"
                v-model.number="formData.database.port"
                type="number"
                class="input text-base sm:text-sm"
                placeholder="5432"
              />
            </div>
          </div>

          <div class="flex items-center justify-between gap-3 rounded-[var(--su-control-radius)] border border-default p-3">
            <div>
              <p id="setup-tls-label" class="text-sm font-medium text-highlighted">
                {{ t('setup.redis.enableTls') }}
              </p>
              <p id="setup-tls-hint" class="mt-1 text-sm text-muted">
                {{ t('setup.redis.enableTlsHint') }}
              </p>
            </div>
            <Toggle v-model="formData.redis.enable_tls" aria-labelledby="setup-tls-label" aria-describedby="setup-tls-hint" />
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label for="setup-database-username" class="input-label">{{ t('setup.database.username') }}</label>
              <input
                id="setup-database-username"
                v-model="formData.database.user"
                type="text"
                class="input text-base sm:text-sm"
                placeholder="postgres"
              />
            </div>
            <div>
              <label for="setup-database-password" class="input-label">{{ t('setup.database.password') }}</label>
              <input
                id="setup-database-password"
                v-model="formData.database.password"
                type="password"
                class="input text-base sm:text-sm"
                :placeholder="t('setup.database.passwordPlaceholder')"
              />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label for="setup-database-databaseName" class="input-label">{{ t('setup.database.databaseName') }}</label>
              <input
                id="setup-database-databaseName"
                v-model="formData.database.dbname"
                type="text"
                class="input text-base sm:text-sm"
                placeholder="sub2api"
              />
            </div>
            <div>
              <label for="setup-database-sslMode" class="input-label">{{ t('setup.database.sslMode') }}</label>
              <Select
                id="setup-database-sslMode"
                :aria-label="t('setup.database.sslMode')"
                v-model="formData.database.sslmode"
                :options="[
                  { value: 'disable', label: t('setup.database.ssl.disable') },
                  { value: 'require', label: t('setup.database.ssl.require') },
                  { value: 'verify-ca', label: t('setup.database.ssl.verifyCa') },
                  { value: 'verify-full', label: t('setup.database.ssl.verifyFull') }
                ]"
              />
            </div>
          </div>

          <UButton
            type="button"
            @click="testDatabaseConnection"
            :disabled="testingDb"
            :aria-busy="testingDb"
            block
            color="neutral"
            variant="outline"
            aria-live="polite"
            class="min-h-11 whitespace-normal sm:min-h-9"
          >
            <LoadingSpinner v-if="testingDb" size="sm" aria-hidden="true" />
            <Icon v-else-if="dbConnected" name="check" size="md" class="text-green-500" :stroke-width="2" />
            {{
              testingDb
                ? t('setup.status.testing')
                : dbConnected
                  ? t('setup.status.success')
                  : t('setup.status.testConnection')
            }}
          </UButton>
        </div>

        <!-- Step 2: Redis -->
        <div v-if="currentStep === 1" class="space-y-6">
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label for="setup-redis-host" class="input-label">{{ t('setup.redis.host') }}</label>
              <input
                id="setup-redis-host"
                v-model="formData.redis.host"
                type="text"
                class="input text-base sm:text-sm"
                placeholder="localhost"
              />
            </div>
            <div>
              <label for="setup-redis-port" class="input-label">{{ t('setup.redis.port') }}</label>
              <input
                id="setup-redis-port"
                v-model.number="formData.redis.port"
                type="number"
                class="input text-base sm:text-sm"
                placeholder="6379"
              />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label for="setup-redis-username" class="input-label">{{ t('setup.redis.username') }}</label>
              <input
                id="setup-redis-username"
                v-model="formData.redis.username"
                type="text"
                class="input text-base sm:text-sm"
                :placeholder="t('setup.redis.usernamePlaceholder')"
              />
            </div>
            <div>
              <label for="setup-redis-password" class="input-label">{{ t('setup.redis.password') }}</label>
              <input
                id="setup-redis-password"
                v-model="formData.redis.password"
                type="password"
                class="input text-base sm:text-sm"
                :placeholder="t('setup.redis.passwordPlaceholder')"
              />
            </div>
            <div>
              <label for="setup-redis-database" class="input-label">{{ t('setup.redis.database') }}</label>
              <input
                id="setup-redis-database"
                v-model.number="formData.redis.db"
                type="number"
                class="input text-base sm:text-sm"
                placeholder="0"
              />
            </div>
          </div>

          <div class="flex items-center justify-between gap-3 rounded-[var(--su-control-radius)] border border-default p-3">
            <div>
              <p id="setup-tls-label" class="text-sm font-medium text-highlighted">
                {{ t('setup.redis.enableTls') }}
              </p>
              <p id="setup-tls-hint" class="mt-1 text-sm text-muted">
                {{ t('setup.redis.enableTlsHint') }}
              </p>
            </div>
            <Toggle v-model="formData.redis.enable_tls" aria-labelledby="setup-tls-label" aria-describedby="setup-tls-hint" />
          </div>

          <UButton
            type="button"
            @click="testRedisConnection"
            :disabled="testingRedis"
            :aria-busy="testingRedis"
            block
            color="neutral"
            variant="outline"
            aria-live="polite"
            class="min-h-11 whitespace-normal sm:min-h-9"
          >
            <LoadingSpinner v-if="testingRedis" size="sm" aria-hidden="true" />
            <Icon
              v-else-if="redisConnected"
              name="check"
              size="md"
              class="text-green-500"
              :stroke-width="2"
            />
            {{
              testingRedis
                ? t('setup.status.testing')
                : redisConnected
                  ? t('setup.status.success')
                  : t('setup.status.testConnection')
            }}
          </UButton>
        </div>

        <!-- Step 3: Admin -->
        <div v-if="currentStep === 2" class="space-y-6">
          <div>
            <label for="setup-admin-email" class="input-label">{{ t('setup.admin.email') }}</label>
            <input
              id="setup-admin-email"
              autocomplete="email"
              v-model="formData.admin.email"
              type="email"
              class="input text-base sm:text-sm"
              placeholder="admin@example.com"
            />
          </div>

          <div>
            <label for="setup-admin-password" class="input-label">{{ t('setup.admin.password') }}</label>
            <input
              id="setup-admin-password"
              autocomplete="new-password"
              v-model="formData.admin.password"
              type="password"
              class="input text-base sm:text-sm"
              :placeholder="t('setup.admin.passwordPlaceholder')"
            />
          </div>

          <div>
            <label for="setup-admin-confirmPassword" class="input-label">{{ t('setup.admin.confirmPassword') }}</label>
            <input
              id="setup-admin-confirmPassword"
              autocomplete="new-password"
              :aria-invalid="!!confirmPassword && formData.admin.password !== confirmPassword"
              :aria-describedby="confirmPassword && formData.admin.password !== confirmPassword ? 'setup-password-error' : undefined"
              v-model="confirmPassword"
              type="password"
              class="input text-base sm:text-sm"
              :placeholder="t('setup.admin.confirmPasswordPlaceholder')"
            />
            <p
              v-if="confirmPassword && formData.admin.password !== confirmPassword"
              id="setup-password-error"
              class="input-error-text"
            >
              {{ t('setup.admin.passwordMismatch') }}
            </p>
          </div>
        </div>

        <!-- Step 4: Complete -->
        <div v-if="currentStep === 3" class="space-y-6">
          <div class="space-y-4">
            <div class="rounded-[var(--su-control-radius)] bg-muted p-4">
              <h3 class="mb-2 text-sm font-medium text-gray-500 dark:text-dark-400">
                {{ t('setup.ready.database') }}
              </h3>
              <p class="text-gray-900 dark:text-white">
                {{ formData.database.user }}@{{ formData.database.host }}:{{
                  formData.database.port
                }}/{{ formData.database.dbname }}
              </p>
            </div>

            <div class="rounded-[var(--su-control-radius)] bg-muted p-4">
              <h3 class="mb-2 text-sm font-medium text-gray-500 dark:text-dark-400">
                {{ t('setup.ready.redis') }}
              </h3>
              <p class="text-gray-900 dark:text-white">
                {{ formData.redis.host }}:{{ formData.redis.port }}
              </p>
            </div>

            <div class="rounded-[var(--su-control-radius)] bg-muted p-4">
              <h3 class="mb-2 text-sm font-medium text-gray-500 dark:text-dark-400">
                {{ t('setup.ready.adminEmail') }}
              </h3>
              <p class="text-gray-900 dark:text-white">{{ formData.admin.email }}</p>
            </div>
          </div>
        </div>

        <!-- Error Message -->
        <div
          v-if="errorMessage"
          role="alert"
          class="mt-6 rounded-xl border border-red-200 bg-red-50 p-4 dark:border-red-800/50 dark:bg-red-900/20"
        >
          <div class="flex items-start gap-3">
            <Icon name="exclamationCircle" size="md" class="flex-shrink-0 text-red-500" />
            <p class="text-sm text-red-700 dark:text-red-400">{{ errorMessage }}</p>
          </div>
        </div>

        <!-- Success Message -->
        <div
          v-if="installSuccess"
          role="status"
          class="mt-6 rounded-xl border border-green-200 bg-green-50 p-4 dark:border-green-800/50 dark:bg-green-900/20"
        >
          <div class="flex items-start gap-3">
            <LoadingSpinner v-if="!serviceReady" size="sm" aria-hidden="true" />
            <Icon v-else name="checkCircle" size="md" class="flex-shrink-0 text-green-500" />
            <div>
              <p class="text-sm font-medium text-green-700 dark:text-green-400">
                {{ t('setup.status.completed') }}
              </p>
              <p class="mt-1 text-sm text-green-600 dark:text-green-500">
                {{
                  serviceReady
                    ? t('setup.status.redirecting')
                    : t('setup.status.restarting')
                }}
              </p>
            </div>
          </div>
        </div>

        <!-- Navigation Buttons -->
        <div class="mt-6 flex flex-wrap justify-between gap-3 border-t border-default pt-5 sm:mt-8">
          <UButton
            v-if="currentStep > 0 && !installSuccess"
            type="button"
            @click="currentStep--"
            color="neutral"
            variant="outline"
            class="min-h-11 sm:min-h-9"
          >
            <Icon name="chevronLeft" size="sm" :stroke-width="2" />
            {{ t('common.back') }}
          </UButton>
          <div v-else></div>

          <UButton
            v-if="currentStep < 3"
            type="button"
            @click="nextStep"
            :disabled="!canProceed"
            class="min-h-11 whitespace-normal sm:min-h-9"
          >
            {{ t('common.next') }}
            <Icon name="chevronRight" size="sm" :stroke-width="2" />
          </UButton>

          <UButton
            v-else-if="!installSuccess"
            type="button"
            @click="performInstall"
            :disabled="installing"
            :aria-busy="installing"
            class="min-h-11 whitespace-normal sm:min-h-9"
          >
            <LoadingSpinner v-if="installing" size="sm" style="color: inherit" aria-hidden="true" />
            {{ installing ? t('setup.status.installing') : t('setup.status.completeInstallation') }}
          </UButton>
        </div>
      </section>
    </div>
  </main>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import { ref, reactive, computed, watch } from 'vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { useI18n } from 'vue-i18n'
import { testDatabase, testRedis, install, type InstallRequest } from '@/api/setup'
import { buildGatewayUrl } from '@/api/client'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()

const steps = computed(() => [
  { id: 'database', title: t('setup.database.title'), description: t('setup.database.description') },
  { id: 'redis', title: t('setup.redis.title'), description: t('setup.redis.description') },
  { id: 'admin', title: t('setup.admin.title'), description: t('setup.admin.description') },
  { id: 'complete', title: t('setup.ready.title'), description: t('setup.ready.description') }
])

const currentStep = ref(0)
const stepTitle = ref<HTMLElement | null>(null)
watch(currentStep, () => stepTitle.value?.focus(), { flush: 'post' })

const errorMessage = ref('')
const installSuccess = ref(false)

// Connection test states
const testingDb = ref(false)
const testingRedis = ref(false)
const dbConnected = ref(false)
const redisConnected = ref(false)
const installing = ref(false)
const confirmPassword = ref('')
const serviceReady = ref(false)

// Default server port
const getCurrentPort = (): number => {
  const port = window.location.port
  if (port) {
    return parseInt(port, 10)
  }

  return window.location.protocol === 'https:' ? 443 : 80
}

const formData = reactive<InstallRequest>({
  database: {
    host: 'localhost',
    port: 5432,
    user: 'postgres',
    password: '',
    dbname: 'sub2api',
    sslmode: 'disable'
  },
  redis: {
    host: 'localhost',
    port: 6379,
    username: '',
    password: '',
    db: 0,
    enable_tls: false
  },
  admin: {
    email: '',
    password: ''
  },
  server: {
    host: '0.0.0.0',
    port: getCurrentPort(), // Use current port from browser
    mode: 'release'
  }
})

const canProceed = computed(() => {
  switch (currentStep.value) {
    case 0:
      return dbConnected.value
    case 1:
      return redisConnected.value
    case 2:
      return (
        formData.admin.email &&
        formData.admin.password.length >= 8 &&
        formData.admin.password === confirmPassword.value
      )
    default:
      return true
  }
})

async function testDatabaseConnection() {
  testingDb.value = true
  errorMessage.value = ''
  dbConnected.value = false

  try {
    await testDatabase(formData.database)
    dbConnected.value = true
  } catch (error: unknown) {
    const err = error as { response?: { data?: { detail?: string; message?: string } }; message?: string }
    errorMessage.value =
      err.response?.data?.detail || err.response?.data?.message || err.message || 'Connection failed'
  } finally {
    testingDb.value = false
  }
}

async function testRedisConnection() {
  testingRedis.value = true
  errorMessage.value = ''
  redisConnected.value = false

  try {
    await testRedis(formData.redis)
    redisConnected.value = true
  } catch (error: unknown) {
    const err = error as { response?: { data?: { detail?: string; message?: string } }; message?: string }
    errorMessage.value =
      err.response?.data?.detail || err.response?.data?.message || err.message || 'Connection failed'
  } finally {
    testingRedis.value = false
  }
}

function nextStep() {
  if (canProceed.value) {
    errorMessage.value = ''
    currentStep.value++
  }
}

async function performInstall() {
  installing.value = true
  errorMessage.value = ''

  try {
    await install(formData)
    installSuccess.value = true
    // Start polling for service restart
    waitForServiceRestart()
  } catch (error: unknown) {
    const err = error as { response?: { data?: { detail?: string; message?: string } }; message?: string }
    errorMessage.value =
      err.response?.data?.detail || err.response?.data?.message || err.message || 'Installation failed'
  } finally {
    installing.value = false
  }
}

// Wait for service to restart and become available
async function waitForServiceRestart() {
  const maxAttempts = 60 // Increase to 60 attempts, ~60 seconds max
  const interval = 1000 // 1 second between attempts

  // Wait a moment for the service to start restarting
  await new Promise((resolve) => setTimeout(resolve, 3000))

  for (let attempt = 0; attempt < maxAttempts; attempt++) {
    try {
      // Use setup status endpoint as it tells us the real mode
      // Service might return 404 or connection refused while restarting
      const response = await fetch(buildGatewayUrl('/setup/status'), {
        method: 'GET',
        cache: 'no-store'
      })

      if (response.ok) {
        const data = await response.json()
        // If needs_setup is false, service has restarted in normal mode
        if (data.data && !data.data.needs_setup) {
          serviceReady.value = true
          // Redirect to login page after a short delay
          setTimeout(() => {
            window.location.href = '/login'
          }, 1500)
          return
        }
      }
    } catch {
      // Service not ready or network error during restart, continue polling
    }

    await new Promise((resolve) => setTimeout(resolve, interval))
  }

  // If we reach here, service didn't restart in time
  // Show a message to refresh manually
  errorMessage.value = t('setup.status.timeout')
}
</script>
