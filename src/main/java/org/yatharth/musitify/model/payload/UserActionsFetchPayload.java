package org.yatharth.musitify.model.payload;

import lombok.AllArgsConstructor;
import lombok.Builder;
import lombok.Data;
import lombok.NoArgsConstructor;
import org.yatharth.musitify.model.MUserAction;

import java.util.List;

@AllArgsConstructor
@NoArgsConstructor
@Data
@Builder
public class UserActionsFetchPayload {
    private List<MUserAction> actions;
}
