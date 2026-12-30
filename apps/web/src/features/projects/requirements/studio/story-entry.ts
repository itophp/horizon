import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { developmentStatus, librarySchema } from "../model";

const schema = librarySchema.shape.stories.element
  .pick({
    name: true,
    role: true,
    description: true,
  })
  .extend({
    appId: z.string().nullable(),
    developmentStatus: developmentStatus.or(z.literal("")),
  });

export type StoryEntry = z.infer<typeof schema>;

export function useStoryEntry() {
  return useForm<StoryEntry>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: "",
      appId: null,
      role: "",
      description: "",
      developmentStatus: "",
    },
  });
}
