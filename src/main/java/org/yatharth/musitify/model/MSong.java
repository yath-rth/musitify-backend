package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;

@AllArgsConstructor
@NoArgsConstructor
@Data
public class MSong {
    private String id;
    private String title;
    private String artist;
    private String url;
}
