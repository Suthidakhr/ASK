"use client";
import { useEffect } from "react";

export default function N8nChat() {
  useEffect(() => {
    if (process.env.NODE_ENV !== "production") return;

    // Webhook URL comes from env so it never lives in source control and can be rotated without a code change.
    const webhookUrl = process.env.NEXT_PUBLIC_N8N_CHAT_URL;
    if (!webhookUrl) return;

    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = "https://cdn.jsdelivr.net/npm/@n8n/chat/dist/style.css";
    document.head.appendChild(link);

    const script = document.createElement("script");
    script.type = "module";
    script.innerHTML = `
      import('https://cdn.jsdelivr.net/npm/@n8n/chat/dist/chat.bundle.es.js')
        .then(({ createChat }) => {
          createChat({
            webhookUrl: ${JSON.stringify(webhookUrl)},
            initialMessages: [
              'สวัสดีครับ! ผมคือ ASK AI',
              'ถามได้เลยครับ เช่น วิเคราะห์หุ้น PTT, สรุปข่าวพลังงานวันนี้, หรือแนวโน้มตลาด',
            ],
            i18n: {
              en: {
                title: 'ASK AI',
                subtitle: 'ผู้ช่วย AI ด้านการเงินและการลงทุน',
                footer: '',
                getStarted: 'เริ่มสนทนา',
                inputPlaceholder: 'ถามเกี่ยวกับหุ้น ข่าว หรือการลงทุน...',
                closeButtonTooltip: 'ปิด',
              },
            },
          });
        })
        .catch(() => {});
    `;
    document.body.appendChild(script);
  }, []);

  return null;
}
