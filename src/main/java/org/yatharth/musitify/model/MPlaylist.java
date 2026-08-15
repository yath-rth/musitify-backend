package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;

@NoArgsConstructor
@AllArgsConstructor
@Data
public class MPlaylist {
    private String id;
    private String user_id;
    private String name;
    private long created_on;
}
