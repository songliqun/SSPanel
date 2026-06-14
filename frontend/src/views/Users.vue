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
        <el-table-column prop="email" label="邮箱" width="200" />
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
        <el-table-column label="操作" width="200">
          <template #default="{ row }">
            <el-button size="small" @click="showEditDialog(row)">编辑</el-button>
            <el-button size="small" type="danger" @click="deleteUser(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="isEdit ? '编辑用户' : '添加用户'" width="500px">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item label="用户名" prop="username" v-if="!isEdit">
          <el-input v-model="form.username" />
        </el-form-item>
        <el-form-item label="密码" prop="password" v-if="!isEdit">
          <el-input v-model="form.password" type="password" show-password />
        </el-form-item>
        <el-form-item label="邮箱" prop="email">
          <el-input v-model="form.email" />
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
import { userAPI } from '@/api'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'

const users = ref<any[]>([])
const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(0)
const submitting = ref(false)

const form = reactive({
  username: '',
  password: '',
  email: '',
  role: 'user',
  isActive: true,
  expiresAt: '',
  trafficLimit: 0,
})

const rules = reactive<FormRules>({
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
  email: [
    { required: true, message: '请输入邮箱', trigger: 'blur' },
    { type: 'email', message: '请输入有效的邮箱地址', trigger: 'blur' },
  ],
})

const formRef = ref<FormInstance>()

onMounted(loadUsers)

async function loadUsers() {
  try {
    users.value = await userAPI.list()
  } catch (error) {
    console.error(error)
  }
}

function showAddDialog() {
  isEdit.value = false
  Object.assign(form, {
    username: '',
    password: '',
    email: '',
    role: 'user',
    isActive: true,
    expiresAt: '',
    trafficLimit: 0,
  })
  dialogVisible.value = true
}

function showEditDialog(row: any) {
  isEdit.value = true
  editingId.value = row.id
  Object.assign(form, {
    username: row.username,
    password: '',
    email: row.email,
    role: row.role,
    isActive: row.isActive,
    expiresAt: row.expiresAt ? row.expiresAt.split('T')[0] : '',
    trafficLimit: row.trafficLimit,
  })
  dialogVisible.value = true
}

async function submitForm() {
  if (!formRef.value) return
  await formRef.value.validate(async (valid) => {
    if (valid) {
      submitting.value = true
      try {
        const data = { ...form }
        if (!isEdit.value) {
          await userAPI.create(data)
          ElMessage.success('用户添加成功')
        } else {
          await userAPI.update(editingId.value, data)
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

function formatTraffic(bytes: number): string {
  if (bytes === 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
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
</script>

<style scoped>
.users {
  padding: 20px;
}
</style>
