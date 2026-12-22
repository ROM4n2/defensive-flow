import React from "react";
import { AlertCircle, X } from "lucide-react";
import type { AppError } from "../types";

interface TopBannersProps {
  demoMode: boolean;
  bannerError: AppError | null;
  onExitDemo: () => void;
  onDismissError: () => void;
}

export const TopBanners: React.FC<TopBannersProps> = ({
  demoMode,
  bannerError,
  onExitDemo,
  onDismissError
}) => (
  <>
    {demoMode && (
      <div className="demo-banner">
        <span>内置演示模式 · 仅预览完整交互与视觉效果，不会读写你的仓库</span>
        <button className="btn sm" type="button" onClick={onExitDemo}>
          退出演示
        </button>
      </div>
    )}
    {bannerError && (
      <div className="error-banner">
        <span className="error-banner-left">
          <AlertCircle size={14} />
          <span>
            <strong>{bannerError.message}</strong>
            {bannerError.detail ? ` — ${bannerError.detail}` : ""}
          </span>
        </span>
        <button className="icon-btn" type="button" onClick={onDismissError} title="关闭提示">
          <X size={14} />
        </button>
      </div>
    )}
  </>
);
