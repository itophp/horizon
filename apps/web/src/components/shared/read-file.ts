import { ApiError } from "@/api/client/request";

export function readFileBase64(file: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new ApiError("file_read_failed", 400));
    reader.onload = () => {
      const content =
        typeof reader.result === "string" ? reader.result.split(",")[1] : "";
      if (content) resolve(content);
      else
        reject(
          new ApiError(
            file.size === 0 ? "file_empty" : "file_read_failed",
            400,
          ),
        );
    };
    reader.readAsDataURL(file);
  });
}
