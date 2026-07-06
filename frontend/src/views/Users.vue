<template>
  <div class="users">
    <el-card>
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>用户管理</span>
          <el-button type="primary" @click="showAddDialog">添加用户</el-button>
        </div>
      </template>

      <el-table :data="users" style="width: 100%">
        <el-table-column prop="id" label="ID" width="60" />
        <el-table-column prop="username" label="用户名" width="120" />
        <el-table-column prop="uuid" label="UUID" min-width="200">
          <template #default="{ row }">
            <span style="font-family: monospace; font-size: 12px;" :title="row.uuid">{{ row.uuid || '-' }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="role" label="角色" width="80">
          <template #default="{ row }">
            <el-tag :type="row.role === 'admin' ? 'danger' : 'primary'">{{ row.role }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="isActive" label="状态" width="80">
          <template #default="{ row }">
            <el-tag :type="row.isActive ? 'success' : 'info'">{{ row.isActive ? '启用' : '禁用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="trafficUsed" label="已用流量" width="120">
          <template #default="{ row }">
            {{ formatTraffic(row.trafficUsed) }}
          </template>
        </el-table-column>
        <el-table-column prop="trafficLimit" label="流量限制" width="120">
          <template #default="{ row }">
            {{ row.trafficLimit === 0 ? '无限制' : formatTraffic(row.trafficLimit) }}
          </template>
        </el-table-column>
        <el-table-column prop="expiresAt" label="到期时间" width="180" />
        <el-table-column label="操作" width="380">
          <template #default="{ row }">
            <el-button size="small" @click="copySubscriptionUrl(row)">
              <el-icon><CopyDocument /></el-icon>
              订阅地址
            </el-button>
            <el-button size="small" type="warning" @click="resetTraffic(row)">
              <el-icon><Refresh /></el-icon>
              重置流量
            </el-button>
            <el-button size="small" @click="showEditDialog(row)">编辑</el-button>
            <el-button size="small" type="danger" @click="deleteUser(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="isEdit ? '编辑用户' : '添加用户'" width="600px">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item label="用户名" prop="username" v-if="!isEdit">
          <el-input v-model="form.username" />
        </el-form-item>
        <el-form-item label="密码" prop="password" v-if="!isEdit">
          <el-input v-model="form.password" type="password" show-password />
        </el-form-item>
        <el-form-item label="UUID" v-if="isEdit">
          <div style="display: flex; align-items: center; gap: 8px; width: 100%;">
            <el-input v-model="form.uuid" readonly style="flex: 1;" />
            <el-button type="warning" @click="resetUuid" :loading="resettingUuid">
              <el-icon><Refresh /></el-icon>
              重置
            </el-button>
          </div>
        </el-form-item>
        <el-form-item label="角色" prop="role">
          <el-select v-model="form.role">
            <el-option label="管理员" value="admin" />
            <el-option label="用户" value="user" />
          </el-select>
        </el-form-item>
        <el-form-item label="启用状态">
          <el-switch v-model="form.isActive" />
        </el-form-item>
        <el-form-item label="免费节点" v-if="isEdit">
          <el-switch v-model="form.enableFreeNode" />
        </el-form-item>
        <el-form-item label="路由器模式" v-if="isEdit">
          <el-switch v-model="form.routerMode" />
        </el-form-item>
        <el-form-item label="到期时间">
          <el-date-picker
            v-model="form.expiresAt"
            type="date"
            placeholder="选择日期"
            format="YYYY-MM-DD"
            value-format="YYYY-MM-DD"
          />
        </el-form-item>
        <el-form-item label="流量限制(GB)">
          <el-input-number v-model="form.trafficLimit" :min="0" :step="1024" />
        </el-form-item>
        <el-form-item label="可访问节点" v-if="isEdit">
          <el-checkbox-group v-model="selectedNodeIds">
            <div v-for="node in nodeList" :key="'n-' + node.id" style="display: contents;">
              <!-- 通过前置节点访问（仅当节点配置了前置节点时显示） -->
              <el-checkbox
                v-if="node.parentNodeType"
                :label="-node.id"
                style="margin-right: 12px; margin-bottom: 6px; display: inline-block;"
              >
                {{ getParentNodeLabel(node) }} → {{ node.name }} ({{ node.protocol.toUpperCase() }})
              </el-checkbox>
              <!-- 直接访问 -->
              <el-checkbox
                :label="node.id"
                style="margin-right: 12px; margin-bottom: 6px; display: inline-block;"
              >
                {{ node.name }} ({{ node.protocol.toUpperCase() }})
              </el-checkbox>
            </div>
          </el-checkbox-group>
          <div v-if="nodeList.length === 0" style="color: #999; font-size: 13px;">
            暂无可用节点
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitForm" :loading="submitting">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue'
import { userAPI, nodeAPI } from '@/api'
import { ElMessage, ElMessageBox } from 'element-plus'
import { CopyDocument, Refresh } from '@element-plus/icons-vue'
import type { FormInstance, FormRules } from 'element-plus'

const users = ref<any[]>([])
const nodeList = ref<any[]>([])
const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(0)
const submitting = ref(false)
const selectedNodeIds = ref<number[]>([])
const resettingUuid = ref(false)

const form = reactive({
  username: '',
  password: '',
  uuid: '',
  role: 'user',
  isActive: true,
  enableFreeNode: false,
  routerMode: false,
  expiresAt: '',
  trafficLimit: 0,
})

const rules = reactive<FormRules>({
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
})

const formRef = ref<FormInstance>()

onMounted(async () => {
  await Promise.all([loadUsers(), loadNodes()])
})

async function loadUsers() {
  try {
    users.value = await userAPI.list()
  } catch (error) {
    console.error(error)
  }
}

async function loadNodes() {
  try {
    nodeList.value = await nodeAPI.list()
  } catch (error) {
    console.error(error)
  }
}

async function loadUserNodes(userId: number) {
  try {
    const nodeUsers = await userAPI.userNodes(userId)
    selectedNodeIds.value = nodeUsers.map((nu: any) => {
      // useParent=true 的节点使用负数 ID，与后端约定一致
      return nu.useParent ? -nu.nodeId : nu.nodeId
    })
  } catch (error) {
    console.error(error)
    selectedNodeIds.value = []
  }
}

function getParentNodeLabel(node: any): string {
  if (node.parentNodeType === 'group') {
    return '♻️ 中间节点'
  }
  const parent = nodeList.value.find((n: any) => n.id === node.parentId)
  return parent ? parent.name : `节点(${node.parentId})`
}

function showAddDialog() {
  isEdit.value = false
  Object.assign(form, {
    username: '',
    password: '',
    uuid: '',
    role: 'user',
    isActive: true,
    enableFreeNode: false,
    routerMode: false,
    expiresAt: '',
    trafficLimit: 0,
  })
  selectedNodeIds.value = []
  dialogVisible.value = true
}

async function showEditDialog(row: any) {
  isEdit.value = true
  editingId.value = row.id
  // 后端存储的是字节，表单显示的是GB，需要转换
  const trafficLimitGB = row.trafficLimit > 0 ? row.trafficLimit / Math.pow(1024, 3) : 0
  Object.assign(form, {
    username: row.username,
    password: '',
    uuid: row.uuid || '',
    role: row.role,
    isActive: row.isActive,
    enableFreeNode: row.enableFreeNode !== false,
    routerMode: row.routerMode === true,
    expiresAt: row.expiresAt ? row.expiresAt.split('T')[0] : '',
    trafficLimit: trafficLimitGB,
  })
  selectedNodeIds.value = []
  dialogVisible.value = true
  // 打开对话框后加载该用户的节点分配
  await loadUserNodes(row.id)
}

async function submitForm() {
  if (!formRef.value) return
  await formRef.value.validate(async (valid) => {
    if (valid) {
      submitting.value = true
      try {
        const data = {
          ...form,
          // 表单输入的是GB，后端存储的是字节，需要转换
          trafficLimit: form.trafficLimit > 0 ? Math.round(form.trafficLimit * Math.pow(1024, 3)) : 0,
        }
        if (!isEdit.value) {
          await userAPI.create(data)
          ElMessage.success('用户添加成功')
        } else {
          await userAPI.update(editingId.value, data)
          // 同时保存节点分配
          await userAPI.batchSetNodes(editingId.value, { nodeIds: selectedNodeIds.value })
          ElMessage.success('用户更新成功')
        }
        dialogVisible.value = false
        loadUsers()
      } catch (error) {
        console.error(error)
      } finally {
        submitting.value = false
      }
    }
  })
}

async function resetUuid() {
  try {
    await ElMessageBox.confirm('重置 UUID 会中断正在使用该用户的连接，确定继续吗？', '提示', {
      type: 'warning',
    })
  } catch {
    return
  }

  resettingUuid.value = true
  try {
    const res: any = await userAPI.resetUuid(editingId.value)
    form.uuid = res.uuid
    ElMessage.success('UUID 已重置')
    loadUsers()
  } catch (error) {
    console.error(error)
    ElMessage.error('重置 UUID 失败')
  } finally {
    resettingUuid.value = false
  }
}

function formatTraffic(bytes: number): string {
  if (bytes === 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

async function resetTraffic(row: any) {
  await ElMessageBox.confirm(`确定要重置用户 "${row.username}" 的已用流量吗？`, '提示', {
    type: 'warning',
  })
  try {
    await userAPI.resetTraffic(row.id)
    ElMessage.success('流量已重置')
    loadUsers()
  } catch (error) {
    console.error(error)
    ElMessage.error('重置流量失败')
  }
}

async function deleteUser(row: any) {
  await ElMessageBox.confirm('确定要删除该用户吗？', '提示', {
    type: 'warning',
  })
  try {
    await userAPI.delete(row.id)
    ElMessage.success('用户删除成功')
    loadUsers()
  } catch (error) {
    console.error(error)
  }
}

async function copySubscriptionUrl(row: any) {
  try {
    const res: any = await userAPI.subscriptionUrl(row.id)
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(res.url)
      ElMessage.success('订阅地址已复制到剪贴板')
    } else {
      // 降级方案
      const ta = document.createElement('textarea')
      ta.value = res.url
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
      ElMessage.success('订阅地址已复制到剪贴板')
    }
  } catch (error) {
    console.error(error)
  }
}
</script>

<style scoped>
.users {
  padding: 20px;
}
</style>
