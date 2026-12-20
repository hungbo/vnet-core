<script setup lang="ts">
// Danh sách ảnh của một món hay một lần nhận lại: xem, thêm, bỏ. Trên điện thoại, nút Thêm ảnh mở được camera.
import { ref } from 'vue';
import { ElMessage } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useAuth } from '@/hooks/business/auth';

defineOptions({ name: 'GearPhotos' });

const photos = defineModel<string[]>({ default: () => [] });

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
const uploading = ref(false);

async function upload(file: File) {
  uploading.value = true;
  try {
    const fd = new FormData();
    fd.append('file', file);
    const res: any = await client.post('/upload', fd, { headers: { 'Content-Type': 'multipart/form-data' } });
    if (res?.url) photos.value = [...photos.value, res.url];
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    uploading.value = false;
  }
  // false: ElUpload không tự gửi thêm lần nữa.
  return false;
}
</script>

<template>
  <div class="flex flex-wrap items-center gap-8px">
    <div v-for="(p, i) in photos" :key="p" class="relative">
      <ElImage
        :src="p"
        :preview-src-list="photos"
        :initial-index="i"
        preview-teleported
        fit="cover"
        class="h-64px w-64px rounded-4px"
      />
      <ElButton
        size="small"
        type="danger"
        circle
        class="!absolute !right--6px !top--6px"
        @click="photos = photos.filter(x => x !== p)"
      >
        ×
      </ElButton>
    </div>
    <ElUpload v-if="hasAuth('upload.file')" :show-file-list="false" :before-upload="upload" accept="image/*">
      <ElButton size="small" :loading="uploading">{{ $t('vnetPages.gear.addPhoto') }}</ElButton>
    </ElUpload>
  </div>
</template>
