import { Modal } from "antd";

export function useDiscardDialog() {
  const [modal, holder] = Modal.useModal();
  const confirmDiscard = async (subject: string) => await modal.confirm({
    title: "放弃未保存的修改？",
    content: subject + "尚未保存，放弃后无法恢复。",
    okText: "放弃修改",
    okButtonProps: { danger: true },
    cancelText: "继续编辑",
    autoFocusButton: "cancel",
  });
  return { confirmDiscard, discardHolder: holder };
}
