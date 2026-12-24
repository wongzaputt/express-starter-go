// เปลี่ยนบริษัท ตาราง หรือบัญชี แล้วแสดงผลทันที ไม่ต้องกดปุ่ม
for (const el of document.querySelectorAll("select.auto")) {
  el.addEventListener("change", () => el.form.requestSubmit());
}

// บอกว่ากำลังทำงาน ตารางใหญ่อาจใช้เวลาหลายวินาที
for (const form of document.querySelectorAll("form.bar")) {
  form.addEventListener("submit", () => {
    const b = form.querySelector("button.btn");
    if (b) { b.textContent = "กำลังอ่าน…"; b.disabled = true; }
  });
}
window.addEventListener("pageshow", (e) => { if (e.persisted) location.reload(); });

// ความคืบหน้าของการ sync
const bar = document.getElementById("bar");
if (bar) {
  const timer = setInterval(async () => {
    try {
      const s = await (await fetch("/api/status")).json();
      if (!s.running) { clearInterval(timer); location.replace("/"); return; }
      bar.value = s.percent;
      document.getElementById("file").textContent = s.file;
    } catch { clearInterval(timer); }
  }, 700);
}
