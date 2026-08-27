package org.yatharth.musitify.model.payload;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.yatharth.musitify.model.MUserAction;

import java.util.List;

@Data
@AllArgsConstructor
@NoArgsConstructor
@Builder
public class UserActionsPayload {
    private String deviceId;
    private List<MUserAction> actions;
}
