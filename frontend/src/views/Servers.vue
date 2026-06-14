<template>
  <div class="servers">
    <el-card>
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>Xray API服务管理</span>
          <el-button type="primary" @click="showAddDialog">添加服务</el-button>
        </div>
      </template>

      <el-table :data="servers" style="width: 100%">
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column prop="name" label="服务名称" width="150" />
        <el-table-column prop="host" label="API 地址" width="200" />
        <el-table-column prop="xrayApiPort" label="API 端口" width="100" />
        <el-table-column prop="isEnabled" label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.isEnabled ? 'success' : 'info'">
              {{ row.isEnabled ? '启用' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="isOnline" label="在线" width="80">
          <template #default="{ row }">
            <el-tag :type="row.isOnline ? 'success' : 'danger'">
              {{ row.isOnline ? '在线' : '离线' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="description" label="描述" width="200" />
        <el-table-column label="操作" width="350">
          <template #default="{ row }">
            <el-button size="small" @click="showEditDialog(row)">编辑</el-button>
            <el-button size="small" type="success" @click="testConnection(row)">测试连接</el-button>
            <el-button size="small" type="primary" @click="syncToServer(row)">同步配置</el-button>
            <el-button size="small" type="danger" @click="deleteServer(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="isEdit ? '编辑服务' : '添加服务'" width="500px">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item label="服务名称" prop="name">
          <el-input v-model="form.name" placeholder="例如：香港节点" />
        </el-form-item>
        <el-form-item label="API 地址" prop="host">
          <el-input v-model="form.host" placeholder="IP 地址或域名" />
        </el-form-item>
        <el-form-item label="API 端口" prop="xrayApiPort">
          <el-input-number v-model="form.xrayApiPort" :min="1" :max="65535" />
        </el-form-item>
        <el-form-item label="API Key">
          <el-input v-model="form.xrayApiKey" placeholder="可选" />
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="form.description" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item label="启用状态">
          <el-switch v-model="form.isEnabled" />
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
import { serverAPI } from '@/api'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'

const servers = ref<any[]>([])
const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(0)
const submitting = ref(false)

const form = reactive({
  name: '',
  host: '',
  xrayApiPort: 10085,
  xrayApiKey: '',
  description: '',
  isEnabled: true,
})

const rules = reactive<FormRules>({
  name: [{ required: true, message: '请输入服务名称', trigger: 'blur' }],
  host: [{ required: true, message: '请输入 API 地址', trigger: 'blur' }],
})

const formRef = ref<FormInstance>()

onMounted(loadServers)

async function loadServers() {
  try {
    servers.value = await serverAPI.list()
  } catch (error) {
    console.error(error)
  }
}

function showAddDialog() {
  isEdit.value = false
  Object.assign(form, { name: '', host: '', xrayApiPort: 10085, xrayApiKey: '', description: '', isEnabled: true })
  dialogVisible.value = true
}

function showEditDialog(row: any) {
  isEdit.value = true
  editingId.value = row.id
  Object.assign(form, {
    name: row.name,
    host: row.host,
    xrayApiPort: row.xrayApiPort || 10085,
    xrayApiKey: row.xrayApiKey || '',
    description: row.description || '',
    isEnabled: row.isEnabled,
  })
  dialogVisible.value = true
}

async function submitForm() {
  if (!formRef.value) return
  await formRef.value.validate(async (valid) => {
    if (valid) {
      submitting.value = true
      try {
        if (isEdit.value) {
          await serverAPI.update(editingId.value, form)
          ElMessage.success('服务更新成功')
        } else {
          await serverAPI.create(form)
          ElMessage.success('服务添加成功')
        }
        dialogVisible.value = false
        loadServers()
      } catch (error) {
        console.error(error)
      } finally {
        submitting.value = false
      }
    }
  })
}

async function testConnection(row: any) {
  try {
    await serverAPI.testConnection(row.id)
    ElMessage.success('连接测试成功')
  } catch (error) {
    ElMessage.error('连接测试失败')
  }
}

async function syncToServer(row: any) {
  try {
    await serverAPI.sync(row.id)
    ElMessage.success('配置同步成功')
    loadServers()
  } catch (error) {
    ElMessage.error('配置同步失败')
  }
}

async function deleteServer(row: any) {
  await ElMessageBox.confirm('确定要删除该服务吗？', '提示', {
    type: 'warning',
  })
  try {
    await serverAPI.delete(row.id)
    ElMessage.success('服务删除成功')
    loadServers()
  } catch (error) {
    console.error(error)
  }
}
</script>

<style scoped>
.servers {
  padding: 20px;
}
</style>
