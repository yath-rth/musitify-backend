package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.yatharth.musitify.data.entity.ActionType;

@Data
@AllArgsConstructor
@NoArgsConstructor
@Builder
public class MUserAction {
    private int localId;
    private String actionUuid;
    private ActionType type;
    private String songUuid;
    private String playlistUuid;
    private String payload;
    private Long createdAt;
}
