<template>
  <div class="dashboard">
    <el-row :gutter="20">
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="总用户数" :value="stats.totalUsers">
            <template #prefix>
              <el-icon><User /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="服务器数" :value="stats.totalServers">
            <template #prefix>
              <el-icon><Monitor /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="节点数" :value="stats.totalNodes">
            <template #prefix>
              <el-icon><Connection /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <el-statistic title="在线节点" :value="stats.onlineNodes">
            <template #prefix>
              <el-icon><CircleCheckFilled /></el-icon>
            </template>
          </el-statistic>
        </el-card>
      </el-col>
    </el-row>

    <el-row :gutter="20" style="margin-top: 20px">
      <el-col :span="12">
        <el-card>
          <template #header>最近活动</template>
          <el-timeline v-if="recentLogs.length > 0">
            <el-timeline-item
              v-for="log in recentLogs"
              :key="log.id"
              :timestamp="log.createdAt"
              placement="top"
            >
              {{ log.action }} - {{ log.target }}
            </el-timeline-item>
          </el-timeline>
          <el-empty v-else description="暂无活动记录" :image-size="80" />
        </el-card>
      </el-col>
      <el-col :span="12">
        <el-card>
          <template #header>服务器状态</template>
          <el-table v-if="serverStatus.length > 0" :data="serverStatus" style="width: 100%">
            <el-table-column prop="name" label="服务器名称" />
            <el-table-column prop="isOnline" label="状态" width="100">
              <template #default="{ row }">
                <el-tag :type="row.isOnline ? 'success' : 'danger'">
                  {{ row.isOnline ? '在线' : '离线' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="isEnabled" label="启用" width="100">
              <template #default="{ row }">
                <el-tag :type="row.isEnabled ? 'success' : 'info'">
                  {{ row.isEnabled ? '已启用' : '已禁用' }}
                </el-tag>
              </template>
            </el-table-column>
          </el-table>
          <el-empty v-else description="暂无服务器" :image-size="80" />
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { statsAPI, serverAPI } from '@/api'
import { User, Monitor, Connection, CircleCheckFilled } from '@element-plus/icons-vue'

interface OverviewStats {
  totalUsers: number
  totalServers: number
  totalNodes: number
  onlineNodes: number
}

interface OperationLog {
  id: number
  userId: number
  username: string
  action: string
  target: string
  details: string
  ip: string
  createdAt: string
}

interface ServerStatus {
  id: number
  name: string
  isOnline: boolean
  isEnabled: boolean
}

const stats = ref<OverviewStats>({
  totalUsers: 0,
  totalServers: 0,
  totalNodes: 0,
  onlineNodes: 0,
})

const recentLogs = ref<OperationLog[]>([])
const serverStatus = ref<ServerStatus[]>([])

onMounted(async () => {
  try {
    const data = await statsAPI.getOverview()
    stats.value = data as OverviewStats
  } catch (error) {
    console.error('Failed to load overview stats:', error)
  }

  try {
    const logs = await statsAPI.getRecentLogs()
    recentLogs.value = Array.isArray(logs) ? logs : []
  } catch (error) {
    console.error('Failed to load recent logs:', error)
  }

  try {
    const servers = await serverAPI.list()
    serverStatus.value = Array.isArray(servers)
      ? servers.map((s: { id: number; name: string; isOnline: boolean; isEnabled: boolean }) => ({
          id: s.id,
          name: s.name,
          isOnline: s.isOnline,
          isEnabled: s.isEnabled,
        }))
      : []
  } catch (error) {
    console.error('Failed to load server status:', error)
  }
})
</script>

<style scoped>
.dashboard {
  padding: 20px;
}

.stat-card {
  text-align: center;
}
</style>
