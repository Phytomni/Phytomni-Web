import { onMounted, ref } from "vue";

import { getAuthCapabilities } from "@/api/auth";

export function useRegistrationAvailability() {
  const registrationEnabled = ref(false);
  const loading = ref(true);

  const refresh = async () => {
    loading.value = true;
    registrationEnabled.value = false;
    try {
      const response = await getAuthCapabilities();
      registrationEnabled.value =
        response.code === 200 && response.data.registration_enabled === true;
    } catch {
      registrationEnabled.value = false;
    } finally {
      loading.value = false;
    }
  };

  onMounted(refresh);

  return { registrationEnabled, loading, refresh };
}
