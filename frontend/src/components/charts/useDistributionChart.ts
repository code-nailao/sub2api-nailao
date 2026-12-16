import { computed, ref, shallowRef, unref, watch, type Ref } from 'vue'
import { onClickOutside } from '@vueuse/core'
import type { ChartComponentRef } from 'vue-chartjs'
import { ArcElement, Chart as ChartJS, Legend, Tooltip, type ChartOptions } from 'chart.js'
import { distributionColors } from '@/features/sources/usage/distributionColors'
import { useChartTheme } from '@/utils/chartTheme'
import { formatCost, useChartNumbers } from './chartFormat'

ChartJS.register(ArcElement, Tooltip, Legend)

export function distributionData(labels: string[], data: number[], hasOthers = false) {
  // Cycle the palette explicitly so the rows and arcs always agree, even
  // when the ranked items outnumber the palette and Others comes last.
  const backgroundColor = labels.map((_, index) => hasOthers && index === labels.length - 1
    ? '#94a3b8'
    : distributionColors[index % distributionColors.length])
  return { labels, datasets: [{ data, backgroundColor }] }
}

export function useDistributionChart(locale: Ref<string>, isCost: () => boolean) {
  const theme = useChartTheme()
  const { formatNumber, formatTokens } = useChartNumbers(locale)
  const chartRef = shallowRef<ChartComponentRef<'doughnut'> | null>(null)
  const tooltip = ref('')

  // A new canvas must never inherit a tooltip from a previous view.
  watch(chartRef, (_, previous) => {
    if (previous) tooltip.value = ''
  })
  // Touch devices don't send mouseout when the user taps another card.
  const canvas = computed(() => chartRef.value?.chart?.canvas)
  onClickOutside(canvas, () => {
    const chart = chartRef.value?.chart
    if (!chart || !tooltip.value) return
    chart.setActiveElements([])
    chart.tooltip?.setActiveElements([], { x: 0, y: 0 })
    chart.update('none')
  })

  const doughnutOptions = computed<ChartOptions<'doughnut'>>(() => ({
    locale: unref(locale),
    animation: theme.value.animation,
    responsive: true,
    maintainAspectRatio: false,
    cutout: '62%',
    elements: {
      arc: {
        borderAlign: 'inner',
        borderColor: theme.value.surface,
        borderWidth: 1,
        hoverBorderColor: theme.value.accent
      }
    },
    plugins: {
      legend: { display: false },
      tooltip: {
        // The smallest ring is only 7rem. Let the full label wrap outside
        // the canvas, without resizing it or intercepting hover/touch.
        enabled: false,
        external: ({ tooltip: model }) => {
          tooltip.value = model.opacity ? model.body[0]?.lines[0] ?? '' : ''
        },
        callbacks: {
          label: ({ label, raw, dataset }) => {
            const value = raw as number
            const total = dataset.data.reduce((sum, item) => sum + item, 0)
            const percentage = total > 0 ? ((value / total) * 100).toFixed(1) : '0.0'
            const formatted = isCost() ? `$${formatCost(value)}` : formatTokens(value)
            return `${label}: ${formatted} (${percentage}%)`
          }
        }
      }
    }
  }))
  return { chartRef, doughnutOptions, tooltip, formatNumber, formatTokens }
}
